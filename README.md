# Walker

Walker walkes aka as crawls through websites and collects performance and SEO relevant data. The results can be browsed through a very simple web interface. Apart from that they are exposed as prometheus metrics.

**Be careful when crawling your website with walker with aggressive settings, it might take your site down**

## Layout

A monorepo: all Go code is one module in `go/` (`github.com/foomo/walker/go`, binaries in `go/cmd`, every package in `go/internal`), next to the macOS app (`macos/`) and the editor extensions for the semantic shape language server (`editors/`).

## Development

[mise](https://mise.jdx.dev) installs Go and `gotsrpc` from `mise.toml` and runs the common tasks:

```sh
mise install
mise tasks                                   # list all tasks
mise run test
mise run walker cmd/walker/config-example.yaml   # tasks run in go/
mise run generate                            # Go proxy + Swift client
```

## Configuration

```yaml
---
# target of your scrape
target: http://www.bestbytes.de
# number of concurrent go routines
concurrency: 2
# where to run the webinterface
addr: ":3001"
# if you want to ignore <meta name="robots" content="noindex,nofollow"/>
ignorerobots: true
# in some cases using cookies is friendlier to the server
usecookies: true

# ignoring urls
## based on query parameters in this example all links, that contain a queryparameter foo
ignorequerieswith:
  - foo
## skip everything that has a query
ignoreallqueries: true
# what paths (that would be a prefixes)
ignore:
  - /foomo
# run a full scrape cycle on a wall clock aligned schedule (default 0 = restart right after completion)
# 1h => every full hour, 24h => at midnight (local time)
interval: 1h
# shift the schedule, eg interval: 24h and offset: 3h => daily at 03:00
offset: 0s
...
```

## scheduling

With an `interval`, walker idles after a complete scrape cycle until the next boundary. If a cycle does not finish within its interval, walker logs an error and still completes the cycle. It then starts the next cycle immediately, which ends on the following regular boundary, so the schedule resyncs. Overruns and the next start are exposed as prometheus metrics, see below.

## error detection

- everything greater than 400 will be tracked as an error

## external link validation (not implemented yet)

- check external links
- forbidden sites like a stage system 

## seo validation

- missing title, description, h1
- duplication title, description, h1

### semantic shapes

With `shaperoot` (and usually `groupheader`) every page is validated against the *semantic shape* of its group: an html file named `*.semanticshape.html` that describes which landmarks, headings, components, links and JSON-LD a page of that group must have, how strictly, and how it scores. The language is specified in [`go/internal/semanticshape/SPEC.md`](go/internal/semanticshape/SPEC.md), the demo shop (`mise run demo`) comes with a complete example in `go/internal/demoshop/shapes`. Writing shapes is easier with the [editor support](#editor-support).

## Walker in CI

`validator` (`go/cmd/validator`) checks pages against the shapes and the site checks of your repository and sets the exit code, so a pipeline can fail when a preview or staging deployment breaks them. It has two modes:

```sh
validator validate --shape-root shapes --group-header x-next-js-app --base-url https://preview.example.com / /product/1
validator crawl walker.yaml --base-url https://preview.example.com --format github
```

Get it with `go install github.com/foomo/walker/go/cmd/validator@go/vX.Y.Z`, as a static binary from the [releases](https://github.com/foomo/walker/releases) (`validator_<linux|darwin|windows>_<amd64|arm64>` and `checksums.txt`), or as a container image that holds only the validator: `docker build --target validator -t walker-validator .`.

**`validate [flags] <url|file>...`** validates the pages you list, with `--list <file>` one per line (`#` starts a comment). Flags may come before or after the pages. With `--base-url scheme://host` the pages are paths (`/`, `/product/1?a=b`) that are joined to it, so the same list serves every deployment; a url or a file among them is a usage error (exit 1), so a run cannot reach another host by accident. Without it, a page is a url or a file. `--sitemap <url>` (repeatable) adds the urls a sitemap or sitemap index lists to the pages, `--sitemap-sample <n>` takes only the first `n` of each sitemap; a sitemap that cannot be loaded is a load error (exit 2).

- `--spec <dir>`: a spec directory, `shapes/` in it is the shape root and `checks.yaml` the [site checks](docs/superpowers/specs/2026-12-01-site-checks-design.md), both optional. `--shape-root <dir>` and `--checks <file>` name the parts one by one and win over `--spec`. One of the three is required. Site checks (response headers, redirects, protocol, the urls a page references) run on every response; the `probes` of the rule file (assets, a 404 page) are fetched after your pages, any status is fine; a probe written as a path (`/sitemap.xml`) is joined to `--base-url` (`validate`) or to the target's base url (`crawl`), a full url stays as written. `--tag <t>` (repeatable) runs only the checks and the shape elements (`val:tags`, see the shape spec) that have at least one of the tags: the other elements report nothing and the pages get no score; a tag that only checks have leaves the shapes out; `--skip-tag <t>` (repeatable, wins over `--tag`) leaves checks and shape elements out; a `--tag` that neither has is an error. The rule type `subresource` fetches the images and other urls a page references (once per url and request headers, with its own `Accept`, `sample` limits the number) and checks status, headers or redirects of the responses, `cross-page` compares the same entity across pages (`/p/1`, `/fr/p/1`); both put the referencing page in `source`. `equal`, `oracle`, `count`, `noscript` and `jsonld` check what the raw html of a page holds (a JSON-LD price against the visible one, against the catalogue, the tiles of a listing against the count the page declares, content that only sits in `<noscript>`, JSON-LD that disagrees with itself); `size` bounds the gzip size of the selected subtrees (bytes, or share of the compressed document), `nesting` asks that the link of a nested item continues the path of its parent item's link, `click-depth` counts the clicks along real links from the start pages of a `crawl` to the selected pages and fails above `max` (it needs a crawl and fails without one), `reference` takes `allow-file` (every link has to be in a list of urls, one per line, relative to the rule file) and `linked-from` takes `urls-file` (every listed url has to be linked), see `docs/crawl-structure.checks.yaml`; `cross-page` also takes `strip` (regexes removed from the values, such as a language prefix) and `compare: count` (same number of values instead of the same values), see `docs/structure.checks.yaml`; `linked-from` asks that facet and pagination pages are linked with real `<a href>`; `parity` requests pages again as other user agents and diffs the html; `rendered` compares the raw html with the page after its scripts ran and takes `--chrome <path|auto>` (and `--chrome-arg`) or the lighter `--lightpanda <path|auto>` (partial web platform, no Mozilla user agents), `--render-viewport 390x844` sets the window of Chrome (not with `--lightpanda`), `--render-wait` bounds the script time; without a browser it fails instead of passing. See `docs/raw-html.checks.yaml` and, for the browser, [`docs/rendered-checks-howto.md`](docs/rendered-checks-howto.md). Generated metadata (titles, descriptions, Open Graph and card tags): `text` judges one value (exactly one, non-empty, `equals`, `match`, `forbid`, `starts-with`, `ends-with`, `min-length` and `max-length` in characters, `artefacts` for what a template leaves behind - `undefined`, `{{`, doubled or edge separators, doubled whitespace - and `usp` for where the first selling point of a description ends), `template` composes the expected value from `slots` read from the page (`{slot}`, optional parts in `[...]`, a slot left out with `omit-if-in` when another slot already contains it) and accepts the shortening a length limit asks for (`shorten: words` keeps the frame and cuts the slots at a word boundary, `segments` drops trailing parts), `unique` asks that no value occurs on two pages of a `group-by` group, and `check: image` of a `subresource` compares the real size of an image with the rule's and with the size the page declares. `when` takes `url`, `not-url`, `has` and `not-has` on every rule that reads a page, so a rule is limited to a page type, a language or indexable pages; a source takes `raw` and `map`, `normalize` has `locale`, `url` and `fold`. See `docs/seo-metadata.checks.yaml`. `web-vitals` audits the selected pages (`when.url`, `group-by`, `sample`; one of `sample` and `when.url` is required) with the Lighthouse CLI, `--lighthouse <path|auto>` (`$LIGHTHOUSE_BIN`, then `PATH`; also `--lighthouse-arg` and `--lighthouse-timeout`, and `--chrome` names the browser it drives) and fails when a budget breaks: `max-lcp`, `max-fcp`, `max-tbt`, `max-cls` and `min-score` on the median of `runs` audits, `max-lcp-worst` on the slowest one, `max-task` on the longest main-thread task of any run, `lcp-element` (`allow-tags`, `forbid`) and `forbid-shift` on the elements Lighthouse names; `form-factor` is `mobile` (default) or `desktop` and `lighthouse-major` pins the major version. Audits run one at a time and take 20 to 40 seconds each; without `--lighthouse` the rule fails instead of passing. The `--header`s of the run reach Lighthouse only for a rule with `send-headers: true`, and then every origin the page loads from sees them. `allow-origins` (host globs or `scheme://host`), `max-duplicate-downloads` and `lcp-element: {preloaded: true}` read the network log of the same audit, which also lists what scripts and tag managers add later: a request to an origin outside the list, a url downloaded more than `max` times (a cache hit is not a download), an LCP image that no link preload fetched (Lighthouse cuts the `src` it shows at 75 characters, a cut url matches by prefix); `ignore` skips urls by prefix. The `console` rule loads the selected pages in Chrome (`--chrome`, not Lightpanda) and fails on console messages that its `forbid` regex matches, such as `preloaded using link preload but not used` (Chrome gives no level for the messages of a web page, so only the text counts). `check: font-display` of a `subresource` rule reads the css a page links and asks that every `@font-face` has a `font-display` of `font-display: [swap, optional, fallback]` (the default). INP cannot be measured by a navigation audit, `max-tbt` and `max-task` are its lab proxies. `ttfb` sends `requests` plain requests per selected page, each on a fresh connection and one after the other, and judges the `percentile` of the time to the response headers against `max-ttfb`. The measured values are in the json report under `vitals`. See [`docs/web-vitals-howto.md`](docs/web-vitals-howto.md) (install, running locally, headless Chrome, CI), `docs/web-vitals.checks.yaml` and the criteria in `docs/web-vitals-acceptance-checklist.md`. Canonical urls (example `docs/canonical-urls.checks.yaml`): `canonical-of` derives the canonical a page should have from its url - every query parameter outside `allow-params` dropped, the kept ones sorted (`param-order: as-given` keeps the page's order), `strip-fragment: true` also fails a canonical with a fragment - and names what is wrong (no canonical, a dropped or a kept parameter, the order, two canonicals that disagree); `check: indexable` of a `subresource` rule fails a fetched target that a noindex or none keeps out of the index (`X-Robots-Tag`, `meta robots` and `meta googlebot`, or `agent`; judged on the last hop); a rule that judges a page takes `on-status: [404, 410, 3xx]` (default `2xx`: the body of such a response is read and the rule runs on it, a 3xx rule judges the body of the redirect itself, which `validate` requests again without following it, `crawl` sees only the final response) and `when: {robots: disallowed|allowed, indexable: true|false, agent: ...}` (robots.txt of the page's host, read once; a robots.txt that cannot be read fails the rule instead of skipping it); `reference` takes `allow-params` (a finding for every query key outside the list, `[]` forbids any query) and `own: true` (only urls on the `ownhosts`); `cross-page` takes `text: true` or `fingerprint: main` (a hash of the text of the selected elements without scripts and styles, so a changed price or heading under a parameter url fails) next to `attr`, with `strip` and `normalize`; a `header` source (`{header: Link, regex: '<([^>]+)>;\s*rel="?canonical'}`) reads a response header in `equal` and `text` rules. Pages that name each other and sitemaps (example `docs/hreflang.checks.yaml`, nothing in the rules knows what a language is): `reciprocal` asks that every page of the run that a page names with its `sources` (`select` and the `attr` that holds the url) names it back - with `key` (the attribute that says under which name, such as `hreflang`; `key-regex` keeps its first capture group and drops the elements it does not match) under the key the page calls itself, `self: true` that a page that names others names itself, `optional: true` that a page outside the run is not a finding; `sitemap-coverage` asks that every url a page names is listed by a sitemap that `sitemaps` (a regex on the sitemap url, `{key}` stands for the key of the reference) selects and every url such a sitemap lists is named by a page of the run (`expect: [referenced-listed]` or `[listed-referenced]` for one direction; the second needs the run to hold all pages the sitemaps list); `sitemap-agree` asks that the `xhtml:link`s of a sitemap entry equal what the page names in its html (`optional: true` lets a sitemap leave them out). The sitemaps come from the `probes` (an index is followed two levels deep), the pages from the run, so all of it works in `validate` and `crawl` alike; a crawl follows `a[href]`, so the language versions have to be linked to be in it. A `sitemap` rule also takes `absolute: true` (a relative `loc` or link is a finding), `allow-file` (every entry is in the list) and `require-file` (every entry of the list is in the sitemap it starts at, so with `follow` only the index). `text` takes `distinct: true` (no value twice, after `normalize`). Check findings count towards `--fail-on` like shape findings; `--min-score` is shape-only. Host rules (`tls`, `certificate`, a `scope: host` `proto`) probe the `hosts` of the rule file and the https hosts of your pages that match its `ownhosts`; the report has a `host` block each, and they count towards the exit code like a failing page.
- `--variants scheme,case,slash,query,query=<name>=<value>,host=<name>` (`host=` and `query=<name>=<value>` repeatable) expands every target, which has to be a canonical url, into all its misspellings and their combinations: the other scheme, the other hosts (the apex), the path in upper case and capitalized, with a trailing slash, the query parameters in reverse order (`query`) and with a noise parameter appended (`query=gclid=1`, one variant each). A canonical-host check (`docs/canonical-host.checks.yaml`) then asserts one redirect for each of them. Each variant is a page of the run, the report names it by its url.
- `--group <name>` sets the group of every page. Otherwise it is the value of the response header named by `--group-header`, else `default`, which is the `default.semanticshape.html` shape. A page whose group has no shape and no default shape is an error.
- `--header 'Key: Value'` (repeatable, for tokens), `--agent`, `--timeout` (30s), `--insecure` (TLS is verified otherwise), `--concurrency` (4).
- A page that returns non-2xx or is not html is an error and is never validated.

**`crawl [flags] <config.yaml>`** runs one cycle of the walker over the config and validates every html page. All keys of the walker config count (`target`, `ignore`, `depth`, `concurrency`, `groupheader`, `shaperoot`, ...) except `interval` and `offset`. Keep `concurrency` low on preview hosts: the crawl is as aggressive as the config says.

- `--spec`, `--shape-root` and `--checks` replace what the config says (`shaperoot`, `checks`); the config needs one of them. The probes of the checks are fetched after the crawl and are not verified for TLS either.
- `--base-url` replaces the base url of the target (the paths stay) and must be `scheme://host`: the crawler builds its urls from scheme and host plus the config's `paths`, put a path prefix of a preview there, `--shape-root`, `--group-header` and `--concurrency` replace the config's values.
- `--max-pages <n>` stops the crawl and fails with exit 2 when it is reached, so a runaway crawl never passes silently.
- The start paths must load with 200. Any other page that does not load or is not html is *skipped* and listed, never a failure: broken links are not what this checks. A page without a group header uses the default shape, or is skipped if there is none; a page with a group that has no shape is an error.
- It sends no custom headers, cookies follow `usecookies`, and TLS is not verified, as in walker itself.

**Reports and failing** (both modes): `--format text|json|junit|github`, `--color auto|always|never` (the text report: one bulleted line per check that ran, per finding and per state, each with an icon - ✅ passed, ❌ error, ⚠️ warning, ℹ️ info, ⏭️ skipped - and a `Pages:`/`Hosts:`/`Checks:`/`Findings:`/`Time:` summary; findings repeated on a page are one line with `(×N)`; `auto` colors only a terminal and honors `NO_COLOR`, the icons and bullets stay either way), `--output <file>` (default stdout), `--fail-on error|warn|none` (default `error`), `--min-score <percent>` (a page below it fails; pages whose maximum score is 0 are exempt).

- `github` prints workflow commands. They sit on the shape rule (`file` and `line` of the finding's source, joined to `--shape-root`, so run it from the repository root); the same finding on many pages is one annotation that names the first page and the count.
- Every format says how long the run took (loading or crawling, the probes and the host checks, not reading the spec): a `Time:      12.3s` row of the summary in `text`, `durationMs` and `startedAt` in `json`, `time` and `timestamp` on the first `junit` suite only (tools add up the suites of a file). `github` has no place for it.
- `junit` has a test case per page: a failure for a page that breaks the policy, an error for a page that did not load, skipped for a skipped one.
- `json` is `{startedAt, durationMs, truncated, shapeRoot, summary{pages,validated,skipped,errors,failed}, pages[{url,status,group,shape,state,reason,failed,reasons,score{points,max,percent},penalty,findings[{severity,rule,path,message,locator,source,penalty}]}]}`; `state` is `validated`, `skipped` or `error`.

A run that fails for a reason no page can be blamed for says so in every format and on stderr: `crawl truncated: max pages reached` and `no page was validated` (an annotation in `github`, an error test case in `junit`, a line in `text`). Page errors with the same reason are one annotation in `github`.

Exit codes: `0` ok, `1` usage error or errors in the shape files, `2` a page could not be loaded, the crawl could not run or was cut short, or no page was validated at all, `3` the policy is broken (2 wins over 3).

The old form `validator <shape-root> <group> <url|file>` still works: it validates one page and prints the report as text.

GitHub Actions:

```yaml
- uses: actions/checkout@v4
- name: validate the preview
  run: |
    curl -fsSL -o validator https://github.com/foomo/walker/releases/download/go/vX.Y.Z/validator_linux_amd64
    chmod +x validator
    ./validator crawl walker.yaml --base-url "$PREVIEW_URL" --format github
# for a JUnit report instead: --format junit --output report.xml, then upload report.xml
```

GitLab CI:

```yaml
shapes:
  image: alpine
  script:
    - apk add --no-cache curl ca-certificates
    - curl -fsSL -o validator https://github.com/foomo/walker/releases/download/go/vX.Y.Z/validator_linux_amd64
    - chmod +x validator
    - ./validator crawl walker.yaml --base-url "$PREVIEW_URL" --format junit --output report.xml
  artifacts:
    when: always
    reports:
      junit: report.xml
```

## Editor support

`semanticshape-lsp` (`go/cmd/semanticshape-lsp`) is a language server for shape files: completion of the `val:*` elements, rules and values, hover docs, and the lint errors of the whole shape root as diagnostics while typing - unsaved buffers included. It speaks LSP over stdio and only acts on `*.semanticshape.html` files inside a shape root (a directory with `groups/` or `default.semanticshape.html`), so it runs next to the editor's own html support. The extensions in `editors/` start it from the `PATH`:

```sh
mise run lsp                      # install semanticshape-lsp into ~/go/bin
mise run editors                  # the language server + both extensions below
mise run editors:zed              # check that the Zed extension compiles (wasm32-wasip2)
mise run editors:vscode           # package editors/vscode-semanticshape/semanticshape-<version>.vsix, with the server for 5 platforms
mise run editors:vscode:install   # package and install it into VS Code
```

- **Zed** (`editors/zed-semanticshape`): `zed: install dev extension` and choose the directory - Zed builds it with your rustup toolchain. After changes: `zed: rebuild dev extension`.
- **VS Code** (`editors/vscode-semanticshape`): `mise run editors:vscode:install`. The extension bundles `semanticshape-lsp` for macOS, Linux and Windows (`editors:vscode:server` cross-compiles them into `server/`), nothing else needs to be installed. The setting `semanticshape.serverPath` points to another binary, e.g. one you are working on.

After changes to the server: for Zed run `mise run lsp` again, for VS Code `mise run editors:vscode:install` - then restart the language server (`Semantic Shape: Restart Language Server` in VS Code, `editor: restart language server` in Zed). The extensions' READMEs have the details.

## service API

`cmd/walker` serves the gotsrpc `ServiceInterface` on `/service` (`POST /service/<Method>` with a JSON array of arguments):

- `GetScrapes()` summaries of the last complete and the current scrape (either is `null` if there is none), including the performance buckets, P50, P90 and max per group
- `GetResults(filters, page, pageSize)` filtered and paged results, `filters.Scrape` selects `"current"` (default) or `"complete"`. `filters.Path` searches the paths (case insensitive, anywhere in the path, without host and query), `filters.MinDur` / `filters.MaxDur` select a duration range `[MinDur, MaxDur)` like a performance bucket, `filters.Groups` selects groups (`""` for results without one), and the filter options list all groups and performance buckets with their page counts. It also returns the folder tree of all result paths of that scrape with page and error counts, from the same snapshot as the page. A folder's `Prefix` has no trailing slash (e.g. `https://example.com/shop`); used as `filters.Prefix` it selects the folder's own page and everything below it, but not `…/shopping`. Any other prefix matches as a plain string prefix
- `GetBrokenLinks(scrape)` the broken pages (status >= 400 or failed) with the pages linking to them, the most linked first
- `GetRedirects(scrape)` the redirecting urls with their hops, where they end, whether they are permanent, and the pages linking to them - the longest chains first
- `GetLinks(scrape)` every page with the number of pages and links pointing to it and its own links; `GetLinkedFrom(scrape, url, limit)` the pages linking to one url: total, a breakdown by group, and the first `limit` pages with the most links
- `GetGraph(scrape, options)` the site as a graph of folders down to `Depth`, with edges weighted by links. Links to navigation targets - linked from more than `GlobalShare` of the pages - are left out and listed separately
- `GetPageGraph(scrape, options, page, max)` the neighborhood of a page as a graph - the page first, the pages linking to it and linked from it, the most linked up to `max`
- `GetPageFolderLinks(scrape, options, page)` the links of a page to the folder nodes of that graph, without navigation links and links into its own folder
- `GetFolderPages(scrape, options, folder, max)` the pages a folder node of that graph stands for, the `max` most linked, with the links between them
- `GetResult(scrape, url)` the result for a url as a browser sees it: exact match, then ignoring the fragment and credentials, then a result redirecting to the url - `null` if it was not scraped
- `GetStatus()` open / done / pending counts

The Go proxy (`go/internal/service/gotsrpc_gen.go`) is generated from `go/gotsrpc.yaml`, the Swift client (`macos/Walker/Generated/`) from `go/goswiftrpc.yaml`:

```sh
cd go
gotsrpc gotsrpc.yaml
goswiftrpc generate goswiftrpc.yaml
```

`mise run generate` does both; it installs `goswiftrpc` (pre-alpha, no mise support yet) with `go install github.com/foomo/goswiftrpc/cmd/goswiftrpc@latest` on every run.

## macOS app

`macos/Walker.xcodeproj` is a native SwiftUI app (macOS 26) for one or more walker servers. It shows the current and the last complete scrape and browses the results. It compiles the generated client from `macos/Walker/Generated/` directly. The app bundles the `walker` and `configvalidator` binaries, built with the Go from `mise.toml` - run `mise trust && mise install` once before building in Xcode.

```sh
go -C go run ./cmd/walker path/to/config.yaml   # serves on :3001 by default
open macos/Walker.xcodeproj                 # then run the Walker scheme
```

## metrics

Exposed on `/metrics`. Each walker has its own registry (`metrics.New()`), including the go and process collectors. The `walker_scrape_shape_*` metrics only exist with a `shaperoot`.

The same metrics are exposed for the ongoing scrape and the last completed one, distinguished by the label `scrape="current"|"complete"`. `current` is absent while walker waits for the next scheduled cycle, `complete` is absent until the first cycle has completed.

| metric | type | labels |
| --- | --- | --- |
| `walker_scrape_pages` | gauge | `scrape`, `group`, `status` |
| `walker_scrape_jobs_open` | gauge | `scrape` |
| `walker_scrape_request_duration_seconds` | histogram (report performance buckets) | `scrape`, `group` |
| `walker_scrape_started_timestamp_seconds` | gauge | `scrape` |
| `walker_scrape_completed_timestamp_seconds` | gauge | `scrape` (complete only) |
| `walker_scrape_duration_seconds` | gauge, elapsed while running | `scrape` |
| `walker_scrape_shape_score_ratio` | gauge, average share of the maximum shape score per page | `scrape`, `group`, `path` |
| `walker_scrape_shape_penalty` | gauge, average shape penalty per page | `scrape`, `group`, `path` |
| `walker_scrape_shape_findings` | gauge, average number of shape findings per page | `scrape`, `group`, `path`, `severity` |
| `walker_scrape_shape_component_score_ratio` | gauge, share of the maximum score the instances of a component reached | `scrape`, `group`, `component` |
| `walker_scrape_running` | gauge 0/1 | |
| `walker_scrape_next_start_timestamp_seconds` | gauge, only while waiting | |
| `walker_requests_total` | counter | `group`, `status` |
| `walker_scrapes_completed_total` | counter | |
| `walker_scrape_overruns_total` | counter | |

Migrating from the previous metrics:

| old | new |
| --- | --- |
| `walker_scrape_durations_seconds` (summary) | `walker_scrape_request_duration_seconds` (histogram) |
| `walker_scrape_running_total`, `walker_progress_status_code_total` | `walker_scrape_pages`, `walker_requests_total` |
| `walker_scrape_counter_total` | `sum(walker_requests_total)` |
| `walker_progress_gauge_open` / `_complete` | `walker_scrape_jobs_open` / `sum(walker_scrape_pages{scrape="current"})` |
| `walker_validation_score` / `_penalty` (summaries) | `walker_scrape_shape_score_ratio` / `walker_scrape_shape_penalty` |
| `walker_scrape_schema_score_ratio`, `_penalty`, `_findings`, `_component_score_ratio` | `walker_scrape_shape_score_ratio`, `_penalty`, `_findings`, `_component_score_ratio` |
| `walker_scrape_cycle_running` | `walker_scrape_running` |
| `walker_scrape_cycle_duration_seconds` | `walker_scrape_duration_seconds{scrape="complete"}` |
| `walker_scrape_cycle_overruns_total` | `walker_scrape_overruns_total` |
| `walker_scrape_cycle_next_start_timestamp_seconds` | `walker_scrape_next_start_timestamp_seconds` |
