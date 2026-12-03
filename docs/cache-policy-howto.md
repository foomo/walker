# Checking a cache policy with walker

How to turn the acceptance criteria of a cache requirement (hashed assets for a
year, HTML revalidated within minutes, sitemaps within an hour, explicit max-age on
redirects and errors, `Vary: Accept` on negotiated images, no `immutable`) into
checks that run against a deployment. The criteria are those of "Req 4 / Req-04.1 to
Req-04.10"; the rule file is `docs/cache-policy.checks.yaml`, which is the starting
point, and `docs/superpowers/specs/2026-12-02-cache-policy-checks-design.md` says why
the keys exist.

## What the rules do

The rules read response headers, so they need the real responses: run them against
the URL the visitor uses (the CDN in front of the shop), not against the origin. They
check four kinds of response, and the rule file decides which kind a rule is for:

| Kind | Where the URLs come from | Rules |
|---|---|---|
| A page | your fixture list (`validate`) or the crawl (`crawl`) | HTML (04.7), `immutable` and long TTLs (04.2) |
| What a page references | the page itself: stylesheets, scripts, images, `picture` sources, icons, preloads | hashed assets (04.1, 04.4), `immutable` and long TTLs (04.2), image negotiation (04.6) |
| A probe | `probes:` in the rule file, any status accepted | sitemaps (04.8), 404/410/301 (04.9), JSON endpoints (04.10), fonts and CSS images (see Limits) |
| A redirect hop | the chain of any of the above | 301 and 308 (04.9) |

## 1. Set up the spec directory in the project

```
spec/
  checks.yaml      <- copy of docs/cache-policy.checks.yaml, then adapt
  shapes/          <- only if you also use semantic shapes
```

Adapt these in `checks.yaml`, everything else stays:

1. **`ownhosts`**: the shop domain, its asset hosts and the CDN host, as globs
   (`"example.com"`, `"*.example.com"`, `"assets.example.net"`). A rule with `own: true` only
   reports on these hosts, so tag managers, analytics, the review platform and chat
   widgets never produce a finding, which is what the ticket's scope says. A
   third-party asset that is proxied through your own domain is on an own host and
   therefore checked.
2. **The version pattern.** The file uses one placeholder regex, written out in every
   rule that needs it:
   `\.[0-9a-f]{8,}\.[a-z0-9]+(\?|$)|[?&]v=`. Replace it with what your build and
   media library really produce (`main-1a2b3c4d.js`, `?v=1699999999`, `/h/1a2b3c/`)
   with search and replace, the same regex everywhere. The rules mean:
   - URL matches it: must be `public, max-age=31536000` (04.1, 04.4).
   - URL does not match it: must not have a `max-age` above 604800 (04.2, second half).
   Getting this regex wrong is the likeliest way to get false failures or false passes,
   so check it first on a few URLs of each kind (see "Try it").
3. **The tags.** Rules carry `tags: [Req-04.x]`. Add a requirement tag as well
   (`tags: [req-4, Req-04.1]`) if you want to run or report the whole requirement at once.
4. **TTLs** if the ticket's numbers change: they are in the rules (`max: 300` for HTML,
   `3600` for sitemaps and 301/308, `300` for 404/410, `60` for JSON, `604800` for the
   unversioned limit).

## 2. The fixture set

FIXTURE SET v1 is a list of paths, one per page type and language, in a file that is
part of the project (`spec/fixtures-v1.txt`, `#` starts a comment):

```
# home
/de/
/fr/
/it/
# category, product, content, search, checkout step ...
/de/c/damen/
/de/p/12345
...
```

Run it with `--base-url` so the same list serves preview, staging and production. The
subresources of each page (assets, product images in all variants the page references)
are found by the rules' `select`, so the fixture set only has to cover the page types.

Everything that is not a 200 HTML page goes in `probes`, not in the page list: a listed
page that is not 2xx HTML is an error and is not checked as a page. Probes are fetched
after the pages and any status is fine. A probe written as a path is joined to
`--base-url`.

```yaml
probes:
  # Req-04.8: robots.txt, the sitemap index and every sitemap
  - /robots.txt
  - /sitemap_index.xml
  - /sitemaps/de-products-1.xml
  # Req-04.9: error pages and a sample of the redirect mapping
  - /de/this-page-does-not-exist     # 404
  - /de/removed-for-good             # 410
  - /de/old-product-url              # 301
  # Req-04.10: the JSON endpoints the fixture pages call
  - /api/cart/summary
  - /api/product/12345/availability
```

Keep the list of redirect sources and XHR endpoints in the project. Walker has no
browser, so it cannot discover the XHR calls of a page; collect them once from the
network tab (a HAR file) and keep them in `probes`. A script that generates the file from
the sitemap, the redirect mapping or a HAR export is a good idea; there is no flag that
adds probes from outside the file.

## 3. Run it

```sh
validator validate --spec spec --base-url https://www.example.com \
  --list spec/fixtures-v1.txt --format text
```

- The whole requirement: add `--tag req-4`. One criterion: `--tag Req-04.7`. Everything
  but one: `--skip-tag Req-04.5`. A tag no rule has is an error, so a typo cannot pass
  for green.
- CI report: `--format junit --output report.xml`. The checks are a test case per
  rule named `id [tags]`, with the first failing URLs in the failure, so the report
  reads like the ticket. `--format github` makes annotations.
- Exit code: `0` ok, `3` a criterion is broken, `2` a page or probe could not be loaded
  or nothing was checked, `1` a usage or rule-file error (lint errors have line numbers).
- Authenticated or protected hosts: `--header 'Authorization: ...'` goes to the pages, the
  probes and the subresources. `--agent` sets the user agent if the CDN treats bots
  differently.
- Aggressive settings can load a real host. `--concurrency` defaults to 4; the
  subresource rules fetch every distinct asset URL once, `sample: n` on a rule limits it.

To check a whole site instead of a list, `validator crawl walker.yaml --spec spec
--tag req-4` runs one crawl cycle and checks every page it finds the same way. Use the
list for the acceptance run: it is the same pages every time, so two runs are comparable.

### Try it first

Before relying on the rules, break something on purpose and see the rule fail:

1. Run against a page type with the CDN rule switched off, or send a request with a
   header that changes the answer, and look for the expected rule id in the output.
2. Check the version pattern: pick one hashed asset, one product image and one logo
   without a hash, and run with `--tag Req-04.2` and `--tag Req-04.1`. A hashed asset must
   not show up under `long-ttl-*`, an unhashed logo must.

## 4. Criterion by criterion

| Req | In the file | What you provide | Manual |
|---|---|---|---|
| 04.1 hashed assets | `hashed-links`, `hashed-assets` | version pattern, `ownhosts` | fonts and CSS background images, see Limits |
| 04.2 no `immutable`, long TTL only when versioned | `no-immutable-*`, `long-ttl-*` | the same pattern | |
| 04.3 URL changes when the image is replaced | not a response check | | replace a test image in the PIM, compare the image URL of the PDP before and after |
| 04.4 versioned product images | `hashed-assets` (images are in it) | pattern that matches the product image URLs | |
| 04.5 interim state | see below | image selector and host | purge and "visible within 15 minutes" |
| 04.6 `Vary: Accept`, no wrong format | `negotiated-avif-vary`, `no-avif-for-jpeg-clients`, `no-webp-for-jpeg-clients` | add a webp copy of the Vary rule if you serve webp | |
| 04.7 HTML | `html-max-age`, `html-must-revalidate`, `html-validator` | fixture list | |
| 04.8 sitemaps | `sitemap-max-age` | the sitemap URLs as probes, the pattern if your sitemaps are named differently | |
| 04.9 errors and redirects | `error-404-max-age`, `error-410-max-age`, `redirect-301-max-age`, `redirect-308-max-age` | probes: error URLs and a redirect sample | the launch-window decision for a longer 301 |
| 04.10 JSON endpoints | `api-max-age`, `api-validator` | endpoint probes | |

### Req-04.5: the interim state for unversioned product images

While product image URLs have no version token, the browser max-age must be between 86400
and 604800 and the CDN `s-maxage` a year. The example already caps unversioned URLs at
604800 (`long-ttl-assets`). Add the lower bound and the CDN part for the product
images, and switch the interim and the final rules with a decision, so the file says
which state you are in:

```yaml
decisions:
  product-image-versioned: false   # true once Req-04.3 is done

rules:
  - id: product-image-browser-ttl
    tags: [Req-04.5]
    type: subresource
    select: ["img[src*='/media/']", "source[srcset*='/media/']"]   # your product image URLs
    check: header
    name: Cache-Control
    value: {regex: '(?i)(?:^|[ ,])max-age=(\d+)', min: 86400, max: 604800, join: true}
    when: {own: true}
    disabled-if: product-image-versioned
  - id: product-image-cdn-ttl
    tags: [Req-04.5]
    type: subresource
    select: ["img[src*='/media/']", "source[srcset*='/media/']"]
    check: header
    name: Cache-Control
    value: {regex: '(?i)(?:^|[ ,])s-maxage=(\d+)', min: 31536000, join: true}
    when: {own: true}
    disabled-if: product-image-versioned
```

When product images are versioned (Req-04.3 done), set the decision to `true`: the two
rules switch off and `hashed-assets` (04.4) demands the year. The purge and the "15
minutes" stay a manual test with a replaced image, polled from outside the network.

## 5. Reading a failure

A finding says what was seen: `Cache-Control: 301 is above 300 (https://…/de/)`,
`Vary: header missing`, `Content-Type: "image/avif" contains "image/avif", want it
absent`. For a referenced asset the finding names the asset URL and `source`, the first
fixture page that referenced it. The rule id and its tags say which criterion it is.

Common causes:

- Many findings for one URL pattern: the CDN rule matches too much, or the version
  pattern in the file is wrong.
- `long-ttl-*` on a URL you consider versioned: the pattern in `checks.yaml` does not
  match it.
- `Vary: header missing` on an avif: the CDN serves the format by `Accept` without
  saying so, a real Req-04.6 failure.
- `header missing` on a sitemap or a 404: no `Cache-Control` at all, which is exactly what
  04.8 and 04.9 forbid.

## Limits

- **Fonts and CSS background images** are only referenced from CSS files; walker does
  not read CSS yet (a `from: css` source is planned). Until then, list the font and
  background image URLs of the build as `probes` (from the build manifest or a HAR file)
  and they get the page rules: `hashed-*` applies to assets by `subresource`, so for
  probes add a copy of the `hashed-assets` rule written as `type: header` with
  `when: {kind: probe, own: true, url: <pattern>}`.
- **JSON/XHR discovery, redirect mapping sample, sitemap list**: kept as probes by hand.
- **Third parties** are never reported (`own: true`) but are still requested by the
  subresource rules; `sample` counts them. If a page loads a lot of third-party images,
  use selectors that name your own hosts (`img[src^='/'], img[src*='example.com']`).
- A rule matches a header regex line by line unless it has `join: true`. Use `join` for
  `Cache-Control` and `Vary` when the CDN splits the header over several lines.
- Directive names are matched case-sensitively unless the regex starts with `(?i)`.
- Req-04.3, the purge part of 04.5 and the launch-window decision of 04.9 are manual.
