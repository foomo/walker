# Site checks: HTTP, TLS and content rules for crawled pages

## Intent

Launch requirements for a site often read like this: every HTTPS response
carries `Strict-Transport-Security`, every host negotiates h2, TLS 1.0/1.1 are
refused, no page loads a subresource over `http://`. Today they are checked by
hand with curl and testssl. The user wants them as rules that live in a file in
the site's repository, run on a set of pages (a fixed list or a crawl), in CI
or in the walker and its app, and report which rule failed on which URL.

Semantic shapes cover the structure of a page. These rules cover what shapes
cannot see: response headers, protocol, TLS and the URLs a page references.

## Goals

- A rule file (`checks.yaml`) with a small fixed set of rule types, evaluated
  against evidence captured per response, per redirect hop and per host.
- Every rule can carry `tags` (free-form, eg the ids of the acceptance criteria it checks), so a
  failure points back to the ticket. A criterion without a rule is manual.
- The same rules run in the walker's crawl cycles, in `validator validate` and
  `validator crawl` (see `2026-12-01-ci-cli-design.md`) with the same failure
  policy, exit codes and formats.
- Decisions recorded in a ticket (preload yes/no, HTTP/3 yes/no) are values in
  the rule file that switch rules on and off, so "behaviour matches the
  decision" is checkable.
- Rules for the host-level facts (TLS versions, certificate, ALPN, http to https
  redirect) run once per distinct host, not once per page.

## Non-goals

- SSL Labs grades, Cloudflare configuration or API, Search Console, edge log
  analysis, load or "normal load" behaviour, SSLv3 (Go's `crypto/tls` has none;
  testssl stays the tool). These stay a manual checklist.
- Proving that a crawler is a verified Googlebot: that is decided by IP, and a
  crawl from CI cannot have it. `--agent` can send a bot user agent, and the
  rules then show whether the edge challenges or blocks it, nothing more.
- Enumerating subdomains. The host list is given (`hosts`) or discovered from
  crawled pages, never guessed.
- A public Go API (everything stays in `go/internal/`), metrics per rule (a
  follow-up: a counter of failing URLs per tag would let Prometheus alert on
  an HSTS regression).

## Anti-goals

- Changing what a plain crawl does. Without a checks file, the crawler offers no
  h2, records no extra data and behaves as today.
- Keeping every header of every response in memory. Only headers a rule names
  are kept.
- Extra load on the target. Host probes are a handful of handshakes per host,
  once per run; probe URLs are fetched once.

## Constraints

- One Go module; new package `go/internal/sitecheck`; `slog` for logging; `fmt`
  only for program output (CLAUDE.md).
- `crawler` keeps its actor-style core: evidence is captured in `scrape` and the
  client pool, rules are evaluated there on the finished result, like shape
  validation. No shared state in `scrapeloop`. `sitecheck` imports `vo`, not the
  crawler.
- Dependencies stay one way: `crawler` imports `sitecheck`, `sitecheck` imports
  `vo` only. The finding and evidence types therefore live in `vo`.
- The checks file path in the config is relative to the config file, resolved by
  `config.Get` like `shaperoot`.
- Adding fields to `vo.ScrapeResult` or `vo.Status` changes the generated proxy
  and Swift client: regenerate (`mise run generate`), never edit generated files.

## What the code does today

- The client pool builds one `http.Transport` per client with its own
  `TLSClientConfig` and `DialContext`. Go then turns HTTP/2 off, so walker
  speaks HTTP/1.1 only. A rule on the negotiated protocol needs
  `ForceAttemptHTTP2: true`.
- TLS verification is off (`InsecureSkipVerify`), so a certificate rule cannot
  run on the crawl's connections. Host probes dial on their own with
  verification on.
- `scrape` keeps status, content type, group and the redirect chain
  (code and URL per hop). It does not keep headers, the protocol or the TLS
  state. `CheckRedirect` sees the previous response in `req.Response`, so
  headers and protocol per hop are reachable there without touching the loop.
- Only HTML bodies are read. Images, CSS, JS, sitemaps and JSON endpoints are
  never requested unless a link points at them, so they need `probes`.

## Approaches

1. **Rules in Go**, a `ValidationFunc` per site. No rule file, every change is
   code. Rejected: the people who own these requirements do not write Go.
2. **A rule file with a fixed set of rule types**, interpreted by `sitecheck`.
3. **Extend the semantic shape language** with header and TLS rules. Rejected:
   shapes match a parsed document against a tree; here the subject is a
   response, a hop or a host, and the grammar would not carry over.

Chosen: 2.

## Design

### Evidence

Defined in `vo`, filled by the crawler (pages) or the CI fetcher (`validate`):

- `Hop`: URL, status, protocol (`HTTP/1.1`, `HTTP/2.0`), TLS version and ALPN
  when the hop is https, and the headers the rules name (all values, in order).
- `ResponseEvidence`: the hops of one request, the last one is the final
  response. The `http://` to `https://` redirect of a page is its first hops.
- `ScrapeResult` gets `Evidence *ResponseEvidence` and `Checks []CheckFinding`
  (rule id, tags, level, URL, message, observed value).
- Content evidence is not stored: `content` rules run on the parsed document in
  `scrape` and leave findings only.

The set of header names to keep is `Rules.HeaderNames()`, given to the client
pool when the walk starts, together with `Rules.NeedsHTTP2()` for
`ForceAttemptHTTP2`.

### The rule file

```yaml
ownhosts: ["example.com", "*.example.com"]
hosts: [www.example.com, example.com]
probes:
  - https://www.example.com/sitemap.xml
  - https://www.example.com/static/app.css
decisions:
  preload: false
  includesubdomains: false
  http3: true

rules:
  - id: hsts-present
    tags: [Req-01.1]
    type: header
    name: Strict-Transport-Security
    when: {hop: any, scheme: https}
    count: 1
    value: {regex: '^max-age=(\d+)', min: 31536000}
  - id: hsts-includesubdomains
    tags: [Req-01.3]
    type: header
    name: Strict-Transport-Security
    when: {hop: any, scheme: https}
    contains: includeSubDomains
    enabled-if: includesubdomains
  - id: hsts-no-includesubdomains
    tags: [Req-01.3]
    type: header
    name: Strict-Transport-Security
    when: {hop: any, scheme: https}
    absent-text: includeSubDomains
    disabled-if: includesubdomains
  - id: hsts-not-on-http
    type: header
    name: Strict-Transport-Security
    when: {hop: any, scheme: http}
    count: 0
  - id: h2
    tags: [Req-02.1]
    type: proto
    when: {hop: final, host: www.example.com}
    expect: HTTP/2.0
  - id: h2-own-hosts
    tags: [Req-02.2]
    type: proto
    scope: host
    expect: h2
  - id: tls
    tags: [Req-03.1]
    type: tls
    accept: ["1.2", "1.3"]
    refuse: ["1.0", "1.1"]
  - id: cert
    tags: [Req-03.3]
    type: certificate
    verify: true
    names: [www.example.com, example.com]
    min-days: 30
  - id: http-redirect
    type: redirect
    from: http
    to: https
    hops: 1
    code: 301
  - id: no-mixed-content
    tags: [Req-03.5]
    type: subresource-scheme
    forbid: http
    ignore: ["http://www.w3.org/"]
  - id: fixture-200
    tags: [Req-CF.3]
    type: status
    expect: [200]
    when: {kind: page}
```

Rule types (the full set of the first version):

- `header`: on a hop, `count` (exact number of header lines), `value` (regex
  with an optional numeric `min` on the first capture group), `contains`,
  `absent-text`. `name` is matched case-insensitively.
- `proto`: negotiated protocol of a hop, or ALPN of a host (`scope: host`).
- `status`: expected status codes or classes (`3xx`) of a hop.
- `redirect`: the chain from an `http://` start URL: number of hops, code,
  and that it lands on https. Runs on the `http://` form of each host's `/`.
  Later additions to `redirect`: `from` may be `any`, `to` is optional with a
  `target`, `max-hops` bounds the chain (exclusive with `hops`), and a repeated
  url in the chain is always a finding (loop). `target` (`scheme`, `host`,
  `lowercase-path`, `strip-trailing-slash`, the query is never touched, `%XX`
  escapes keep their case, `/` keeps its slash) derives the expected url from the
  requested one: a url that already is the target must not redirect, any other
  must end on it, so a single rule covers canonical urls and every variant of
  them. `target.path-mapping: true` is for legacy urls whose path changes: only
  the first redirect is checked, it must land on the requested path with the
  other normalizations applied (host and scheme first), and `max-hops` bounds
  the rest.
- `reference`: urls a page publishes, checked against patterns. `sources` is a
  list of `{select, attr}` (the attribute of the selected elements) or
  `{select, jsonld: [keys]}` (the string values of those keys anywhere inside
  the JSON-LD of the selected scripts, so `url`, `@id` and the `item` of a
  breadcrumb list). Values resolve against the final page url; anything that is
  not an http(s) url is left alone, `ignore` takes prefixes. `forbid-url` is a
  regex a value must not match, `require-url` one it must (at least one of the
  two). A rule with nothing selected passes. It runs on every page, in the
  crawler too (`CheckDocument`). A JSON-LD block that does not parse is skipped.
- `sitemap`: the same `forbid-url` / `require-url` on the `loc` values and the
  `xhtml:link` hrefs of a sitemap, which has to be a probe: its body is read
  (only for a 2xx response, only when a sitemap rule is active) by `validator`
  and `check`, not by the crawler. `when` (`url`, `host`) picks the sitemaps a
  rule starts at, a body that is no sitemap is a finding. `follow: true` also
  loads the sitemaps of an index (`sample` caps them per index, two levels at
  most, each url once per run) and applies the rule to them; a finding then
  names the sitemap it is in.
- `reference` can also take `self: true` (instead of `forbid-url` and `require-url`):
  every selected value has to equal the page's final URL (scheme, host, path and
  query; the fragment is ignored), e.g. the canonical link.
- `robots`: `select` (CSS selectors) and `attr` (default `href`) pick urls like
  `subresource`, `sample` and `ignore` apply, `agent` is the robots.txt product
  token (default `Googlebot`, a token without a group falls back to `*`). The urls
  are not fetched: after the pages, robots.txt of each scheme and host is read once
  with the run's agent and every url is judged by it. 4xx allows everything; a
  network error, 5xx or any other status is one finding per rule and host (its url
  is the robots.txt) and none of that host's urls is judged. Findings go to the
  page that referenced the url.
- `subresource-scheme`: references in the document (`img`, `script`, `link`
  stylesheet/preload/icon, `source`/`srcset`, `iframe`, `video`, `audio`,
  `embed`, `object`) with a forbidden scheme, `ignore` for exceptions. Plain
  `a href` is a separate warning-level `link-scheme` type, because a link is a
  navigation and costs a redirect, not mixed content.
- `subresource`: fetches what the pages reference and checks the responses.
  `select` (CSS selectors, one or a list) picks elements of each page; their
  `src` and every candidate url of their `srcset` are resolved against the
  final page url (`data:` uris, fragments and anything but http(s) are
  dropped). `check` is `header`, `status`, `redirect` or `canonical` and takes the fields of
  that rule type, so the assertion code is shared. `canonical` is the only one that
  reads the body (2xx html only, 32 MiB at most): the first `link[rel=canonical]`,
  resolved against the url that answered, has to be the requested url; a missing
  or empty canonical is a finding too, a redirect makes it fail because the
  canonical names the final url. `request.headers` are sent
  with the request, replacing the global ones of the same name. `sample: n`
  keeps the first n distinct urls of the run in sorted order (0 = all), so two
  runs check the same urls. A url is fetched once per distinct (url, request
  headers) pair over the whole run, whatever the number of rules and pages; the
  body is not read. A finding's `url` is the subresource, `source` the page that
  referenced it (the first in sorted order); the rule counts as run only on a
  page that is the source of a selected url. A failed request is a finding.
  Findings and passes are attached to the source page, after all pages are
  done (`ci` `checkAcrossPages`, in `Pages` and in `Crawl`).
- `cross-page`: the same entity on several pages has the same values.
  `group-by` is a regex on the path of the requested url (not the final one,
  without the query) with a capture group that names the entity; only matching
  pages take part. `select` and `attr` read a sorted set of values from each
  page, `expect: same` (the only mode, the default) compares them. A group of
  one page is not evaluated. The reference is the most common set, on a tie
  the one of the first page in sorted order; every other page gets a finding
  that names the entity, the pages it differs from and the extra and missing
  values.
- `tls` (host): versions that must complete or must fail a handshake.
- `certificate` (host): verified chain, names covered, days left. A missing
  intermediate is a verify failure, which is stricter than a browser that
  fetches it.

Common keys: `id` (unique), `tags` (a list of free-form strings, eg the ids of the criteria a rule serves), `severity`
(`error` default, `warning`, `info`), `when`, `enabled-if` / `disabled-if`
(a key in `decisions`). `when` filters by `hop` (`final`, `redirect`, `any`;
default `final`), `scheme`, `status` (code or class), `host` (glob),
`content-type` (prefix) and `kind` (`page` crawled or listed, `probe`). Later
additions (`url`, `not-url`, `header`, `own`, `value.max`, `value.optional`,
`subresource.attr`) are in `2026-12-02-cache-policy-checks-design.md`.

Decisions are plain booleans. A rule file where `enabled-if` names an unknown
key is a lint error.

### Evaluation

- `sitecheck.Load(file)` parses, lints (unknown keys, unknown rule types, bad
  regexes, duplicate ids, unknown decisions; errors carry line numbers, like
  `config.Validate`) and returns `*Rules`.
- `Rules.EvaluateResponse(ev *vo.ResponseEvidence, kind) []vo.CheckFinding`
  covers `header`, `proto`, `status`, `redirect` on every hop of the evidence.
- `Rules.EvaluateDocument(doc, baseURL) []vo.CheckFinding` covers `content`
  types.
- `Rules.ProbeHost(ctx, host) HostResult` covers `tls`, `certificate`, host
  `proto`: one `crypto/tls` dial per listed protocol version with `MinVersion`
  and `MaxVersion` pinned (client TLS 1.0 and 1.1 need an explicit
  `MinVersion`), ALPN offered `h2, http/1.1`, a 5 s timeout, one verified
  dial for the certificate.
- A finding says what was observed, not just that a rule failed:
  `Req-01.1 hsts-present: 2 header lines, want 1 (https://www.example.com/404)`.

### Where it runs

- **Crawler:** `config.Config` gets `Checks` (path, relative like `shaperoot`,
  key `checks`). It is loaded where the shape root is, `scrape` fills
  `Evidence` and runs `EvaluateResponse` and `EvaluateDocument`. Probes are
  fetched at the start of a cycle as extra start targets of kind `probe`; they
  are not followed, their links are ignored. Host probes do not run in cycles in
  the first version (see below).
- **CI:** `validate` and `crawl` get `--checks <file>`. `validate` fetches its
  targets itself and builds the evidence, so a fixed fixture list works without
  a crawl; `probes` are added to the targets. After the pages, hosts =
  `hosts` plus every host found in subresource references that matches
  `ownhosts` (this is how "every host the site controls" becomes a list); each
  is probed once, in parallel with a small bound. Hosts outside `ownhosts` are
  listed as "not checked", never failed.
- **Policy and output:** findings are `PageResult` findings of the CI spec;
  `--fail-on` applies to their severity. JSON adds `checks` per page and a
  `hosts` list. JUnit adds a second suite with one test case per rule (named
  `id [tags]`), failing with the first N URLs it failed on, so the report
  reads like the ticket. GitHub annotations have no file for these, they are
  notices without a position.
- **Service and app:** a `Service` call `RunHostChecks(hosts)` for the app (host
  probes are slow and belong on demand, not in a cycle); the page findings show
  in the result inspector next to the shape findings. The app comes last.

### Rules for what a crawler sees

Added after the first cut; the example is `docs/raw-html.checks.yaml`. Pages are
read as the server sends them: no script runs and `<noscript>` is text.

| type | looks at | fails when |
|---|---|---|
| `equal` | `sources` (two or more) of one page | the distinct normalized values differ, or one source has none |
| `oracle` | one source against the `oracle`/`oracle-file` entry of the page | the value differs (`expect: contains`: it lacks the oracle value) |
| `count` | the `select`ed elements | outside `count`/`min`/`max`, or differing from the number the page `declared`s (`expect: at-most` allows less) |
| `noscript` | sources inside `<noscript>` | a value exists there and nowhere outside it |
| `jsonld` | the JSON-LD blocks | invalid JSON, a missing `types` entry or `require`d path, two entities of one type that disagree |
| `linked-from` | the links of all pages | a page `match` selects is not linked from its parent (`from`) or from any page |
| `parity` | the same page requested as each `variant` | status or normalized content differs from the default request |
| `rendered` | raw html against the browser's html | a value exists in only one of them, or the counts differ |

`parity` and `rendered` request pages again after the run, `sample` per
`group-by` group keeps that cheap. `rendered` needs a `Renderer`; without one it
fails once per rule, because a rule that cannot run must not pass. The
renderers in the repository drive a local Chrome (`--dump-dom`, only the user
agent as a request header) or Lightpanda (`fetch --dump html`, all request
headers, but part of the web platform only and no user agent with `Mozilla`).

### Coverage of the launch criteria (the first user)

| AC | Rule | Notes |
|---|---|---|
| 01.1 | `header` on every hop | non-HTML needs `probes`; redirect and 4xx/5xx hops are covered by `hop: any` |
| 01.2 | `header` `count: 1` and `value.min` | |
| 01.3 | `header` pair on `includesubdomains`, `hosts` probes for the subdomain inventory | the inventory itself stays a ticket attachment |
| 01.4 | `header` pair on `preload` | listing on hstspreload.org is manual |
| 02.1 | `proto` on final hops | needs `ForceAttemptHTTP2`, switched on by the rule |
| 02.2 | `proto` `scope: host` | hosts from crawled HTML filtered by `ownhosts` |
| 02.3 | not covered | "normal load" is a log question |
| 02.4 | `header` `alt-svc` on `http3` | `curl --http3` stays manual |
| 03.1 | `tls` | SSLv3 manual |
| 03.2, 03.4 | not covered | SSL Labs, Cloudflare export |
| 03.3 | `certificate` | the observed renewal is manual |
| 03.5 | `subresource-scheme` | |
| CF.1, CF.2 | partly: `status` and `header` (`cf-mitigated`) with `--agent` set | does not prove verified-bot status |
| CF.3 | `status` from a runner outside CH | the runner's location is the pipeline's job |
| CF.4 | not covered | decision text; Google-Extended has no request to send |
| (none) | `hsts-not-on-http`, `http-redirect` | the criteria do not ask for them; the rules protect them |

## Phases

1. `sitecheck` package: file format, lint, `EvaluateResponse`, `EvaluateDocument`
   on hand-built evidence, tests with fixtures. No crawler change.
2. Evidence capture in the crawler (hops via `CheckRedirect`, protocol, TLS state,
   named headers, `ForceAttemptHTTP2` only when a `proto` rule exists), `checks`
   config key and its validation in `config.Validate`, findings on the result.
3. CI: `--checks` for `validate` and `crawl`, probes, host discovery and
   `ProbeHost`, JSON and JUnit extensions. Needs the CI CLI's `PageResult` and
   policy, so it follows that work.
4. Service call and app view; metrics per rule.

Phases 1 and 2 are independent of the CI CLI and cover most criteria.

## Tests

- Rule evaluation on constructed evidence: one case per rule type and per
  failure message; duplicate header lines; header on a 301 hop; `enabled-if`
  both ways; a lint case per error.
- Crawler: demo shop handler wrapped in a middleware that sets, doubles or drops
  `Strict-Transport-Security` on chosen paths, through `httptest.Server` (TLS
  variant for the https rules, `httptest.NewUnstartedServer` with `EnableHTTP2`
  for h2); a redirect chain with a header per hop.
- Host probes against a local `tls.Server` pinned to TLS 1.2 or 1.3, with a
  generated certificate that is expired, has the wrong name, or lacks its
  intermediate. The builder confirms once against a server that really accepts
  TLS 1.0 that a refused handshake is not reported as a pass.
- Content rule: HTML with `http://` in `img`, `srcset`, `link`, an ignored
  `w3.org` URL and a plain link.
- Golden JUnit and JSON output once the CI formatters exist.

## Decided without an answer (my call)

- Package name `sitecheck`, file name `checks.yaml`, config key `checks`.
- Host probes are not part of crawl cycles in the first version: they are slow,
  and a cycle that dials TLS versions per host is not a thing a running walker
  should do by default.
- h2 is opt-in through a `proto` rule, because it changes the transport the
  performance numbers of the same crawl are measured on. A project that wants
  both runs the CI crawl with the rules and the walker without.
- Hosts outside `ownhosts` are reported, not failed.
- Checking CSS and JS bodies for `http://` (Req-03.5 names them) is limited to
  the stylesheets and scripts a page references on `ownhosts`, fetched once per
  run, with `ignore` for XML namespace URLs. It is a second step inside phase 3,
  not part of the first cut of `subresource-scheme`.

## Left to the builder

- The regex flavour limits (Go RE2 is fine), the exact YAML key spelling inside
  `when`, and whether `lint` also warns about rules that nothing can ever match.
- How probes are scheduled inside a cycle without a shared field in
  `scrapeloop` (a start target with a kind is the expectation).
- The cap on URLs listed per rule in JUnit and text output.
- Whether `RunHostChecks` streams results or returns them at once.
