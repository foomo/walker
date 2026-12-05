# Walker as a library

> **Draft.** The commands and code on this page were built and run against the demo shop. Parts
> that do not exist yet are marked **planned**. When it is ready, this moves into
> the README next to "Walker in CI".

`github.com/foomo/walker/go/check` checks pages, or a whole site, against a spec
that lives in your repository, from your own Go program:

- **shapes** describe the structure a page of a group must have (the same
  `*.semanticshape.html` files the walker and the macOS app use),
- **checks** (`checks.yaml`) describe response headers, redirects, the protocol and
  the urls a page references: HSTS on every response, `http://` redirects to
  `https://` in one hop, no `http://` subresources, and so on.

Two ways to use it, the exit code says whether the site passes in both:

- **the `validator` command**, no code: `validator validate --spec spec URL...`,
- **your own `main.go`** on the library, when you want to wrap it, run it in a
  `go test`, or check more than a list of urls.

The API is **v0**: it can still change, release notes say how.

## Requirements

- Go 1.27 or newer (the version in `go/go.mod`).
- The module is `github.com/foomo/walker/go`, the package is `.../go/check`.
  Everything else under `go/internal/` cannot be imported, by design.

## Install

In your project (any Go module):

```sh
go get github.com/foomo/walker/go@v0.1.0-alpha.1   # planned: the first alpha, tag go/v0.1.0-alpha.1
```

Releases are alphas for now: `@latest` skips pre-releases, so name the version.
Until the first alpha is tagged, point the module at a checkout of walker:

```sh
go mod edit -replace github.com/foomo/walker/go=../walker/go
go mod tidy
```

For the command line only, no Go project needed:

```sh
go install github.com/foomo/walker/go/cmd/validator@v0.1.0-alpha.1   # planned, see above
validator -h
```

Until the first alpha is tagged, `go install ./cmd/validator` inside a checkout of
walker puts the same binary in `$(go env GOPATH)/bin`.

If you see `use of internal package ... not allowed`, you imported something other
than `github.com/foomo/walker/go/check`.

## Write a spec

A directory in your repository. Both parts are optional, one is required:

```
spec/
  checks.yaml          what to check on responses and pages
  shapes/              the shape root: default.semanticshape.html, groups/...
```

The shapes are written as described in
[`SPEC.md`](../go/internal/semanticshape/SPEC.md); the macOS app has a live editor
for them. A first `checks.yaml`:

```yaml
# urls fetched after your pages, any status is fine: assets, sitemaps, a 404
probes:
  - https://www.example.com/sitemap.xml
  - https://www.example.com/this-page-does-not-exist
  - http://www.example.com/            # the redirect rule below starts on http://

rules:
  - id: hsts                 # every https response carries it, redirects and 404s too
    tags: [Req-01.1, security]  # free-form, shown in every report next to the id
    type: header
    name: Strict-Transport-Security
    count: 1
    value: {regex: '^max-age=(\d+)', min: 31536000}
    when: {hop: any, scheme: https}

  - id: https-redirect
    tags: [Req-01.5]
    type: redirect
    from: http
    to: https
    hops: 1
    code: 301

  - id: no-mixed-content
    tags: [Req-03.5]
    type: subresource-scheme
    forbid: http
```

Every rule can carry `tags`, a list of free-form strings: a ticket or criterion
id, `security`, a team. They show in brackets after the id in every report
(`❌ hsts [Req-01.1, security]: ...`), are part of the JUnit test case
name, and are in the json. A single tag may be written without brackets. They
mean nothing to walker, so what they say is up to your project.

Rule types today: `header`, `proto`, `status`, `redirect` (on every hop of a
response), `subresource-scheme`, `link-scheme` (on the html of a page). `when`
narrows a rule by hop (`final`, `redirect`, `any`), scheme, status (`404`, `3xx`),
host, content type and kind (`page` or `probe`). `decisions:` plus `enabled-if` /
`disabled-if` switch rules on a recorded decision, e.g. "preload: false". The
design is in
[`2026-12-01-site-checks-design.md`](superpowers/specs/2026-12-01-site-checks-design.md).

### Host checks

Some requirements are about a host, not a page: which TLS versions it speaks,
whether its certificate is valid, whether it negotiates h2. They are rules on a
host, run once per host:

```yaml
ownhosts: [example.com, '*.example.com']   # hosts found on pages that are probed
hosts: [www.example.com, example.com]      # hosts that are always probed

rules:
  - id: tls
    tags: [Req-03.1]
    type: tls
    accept: ["1.2", "1.3"]       # must complete a handshake
    refuse: ["1.0", "1.1"]       # must not

  - id: certificate
    tags: [Req-03.3]
    type: certificate
    verify: true                 # chain complete and trusted, valid for the host
    names: [example.com, www.example.com]
    min-days: 30

  - id: h2-hosts
    tags: [Req-02.2]
    type: proto
    scope: host                  # ALPN, not the protocol of a response
    expect: h2
```

- **Which hosts:** the ones under `hosts`, in that order, then every https host the
  pages touched (the hops of the redirect chain, and the images, scripts,
  stylesheets, fonts and frames of each page) that matches `ownhosts`, sorted. A
  host that does not match is listed as *not checked* and never probed: a CDN you
  do not control is not your finding. Without `ownhosts` only `hosts` is probed.
  `host:port` works, the default is 443.
- **What is probed:** one handshake per TLS version named in `accept` and `refuse`
  (pinned to exactly that version), and one for the certificate and the ALPN.
  Certificates are verified against the system roots, with the chain the server
  sends: a missing intermediate fails, stricter than a browser that fetches it.
- **A host that cannot be reached** gets one finding per rule saying so, never a
  claim that it refused something.
- **Not covered:** SSLv3 (Go has none, use `testssl.sh`), SSL Labs grades, and the
  Cloudflare profile itself.
- A private CA, or a proxy, is `Options.RootCAs` and `Options.Dial` in the library.

Host findings count towards `--fail-on` like any other, and appear in every report:
a `host` block in text, `hosts` in json, the same test case per rule in junit
(`... 1 findings on 1 hosts`), an annotation in github.

Linting happens on load: a typo in `checks.yaml` or in a shape
fails `check.Load` with the file and line.

## Run it with the validator

```sh
# check the pages you list
validator validate --spec spec --group-header x-next-js-app \
  https://staging.example.com/ https://staging.example.com/product/1

# a list of pages from a file, one per line
validator validate --spec spec --list pages.txt --format junit --output report.xml

# crawl a site with a walker config (target, ignore, depth, concurrency, ...)
validator crawl walker.yaml --spec spec --base-url https://preview.example.com --format github
```

`--spec spec` means `spec/shapes` is the shape root and `spec/checks.yaml` the
site checks; `--shape-root` and `--checks` name them one by one and win over
`--spec`. A spec with only `checks.yaml` checks headers and redirects without any
shape. All other flags (`--header` for tokens, `--agent`, `--insecure`,
`--fail-on`, `--min-score`, `--format`, ...) are described in
[Walker in CI](../README.md#walker-in-ci), which this shares the report formats
and exit codes with.

A run looks like this (shortened). Every check that ran gets a line, so a pass
can be told from a check that did not apply. A finding that repeats on a page is
one line with its count, the summary still counts every finding:

```
http://localhost:8080/
  • score 80% (8/10)
  • ✅ content-type [Req-00.1]
  • ❌ hsts [Req-01.1]: Strict-Transport-Security: 0 header lines, want 1 (http://localhost:8080/)
  • ❌ attr:min-length [Req-62.2]: got 0, expected at least 10 (default.semanticshape.html:5) (×7)
  • ❌ failed: 7 error findings, 1 check errors

host www.example.com
  • ✅ tls [Req-03.1]
  • ✅ certificate [Req-03.3]

host cdn.other.com
  • ⏭️ not checked: not in ownhosts

Pages:     1 failed, 1 total
Hosts:     1 skipped, 1 passed, 2 total
Checks:    1 failed, 3 passed, 4 total
Findings:  8 errors, 8 total
Time:      0.4s
```

On a terminal the text report is colored: passes green, errors red, warnings
yellow, what was skipped or not checked dim, and the counts of the summary bold.
`--color auto` (the default) colors only a terminal, not a pipe or `--output`, and
honors `NO_COLOR` and `TERM=dumb`; `--color always` and `never` force it. Only the
text report has colors, `json`, `junit` and `github` never do.

`validated` pages had a shape, `checked` ones only the checks (the probes, or every
page when the spec has no shapes).

**Exit codes:** `0` clean, `1` a usage error or a problem in the spec, `2` a page
could not be loaded, a crawl was cut short or nothing was checked, `3` a finding
broke the policy (2 wins over 3).

**Formats:** `text`; `json` (pages, findings, the list of rules); `junit` (a test
case per page, plus a `walker-checks` suite with one test case per rule, named like
its tags, so the report reads like the ticket); `github` (workflow commands, the
same finding on many pages is one annotation).

**Failing:** `--fail-on error` (default) fails on error findings, `warn` also on
warnings, `none` only reports. `--min-score 80` fails pages whose shape score is
below 80 percent.

## Run only some checks

Tags (see above) select which checks run:

```sh
# only the checks tagged security, for example as a fast gate on every pull request
validator validate --spec spec --tag security https://staging.example.com/

# everything except the slow ones
validator validate --spec spec --skip-tag slow --list pages.txt

# several tags: a rule runs if it has any of them
validator crawl walker.yaml --spec spec --tag security --tag Req-03.1
```

- `--tag` is repeatable. A rule is selected if it has **at least one** of the tags;
  a rule without tags is not selected.
- `--skip-tag` is repeatable and **wins**: a rule with a skipped tag does not run,
  whatever `--tag` says.
- **Shapes have no tags**, so a `--tag` run validates no shapes (pages are reported
  as `checked`, not `validated`). `--skip-tag` leaves the shapes alone.
- A `--tag` that no rule has is an error, because selecting nothing would pass for
  the wrong reason; the message lists the tags there are. A `--skip-tag` that no
  rule has only warns.
- `--tag` needs site checks: with a spec that has only shapes it is an error.
- The report says what ran, a rule that was not selected is simply not there. The
  host checks follow the same selection, a run without a host rule probes no host.

In the library, the same selection is a new spec:

```go
security, err := spec.Select([]string{"security"}, nil) // tags, skipTags
res, err := check.Pages(ctx, security, urls, opts)
```

`spec.Tags()` lists the tags of the checks. `Select` does not change `spec`.

## Write your own program

When the command is not enough, the same thing is a few lines of Go.
`cmd/sitecheck/main.go` in your project:

```go
// sitecheck checks pages, or a whole site, against the spec in a directory.
package main

import (
	"context"
	"flag"
	"fmt"
	"os"
	"os/signal"

	"github.com/foomo/walker/go/check"
)

func main() {
	var (
		specDir     = flag.String("spec", "spec", "directory with shapes/ and checks.yaml")
		groupHeader = flag.String("group-header", "", "response header that names the shape group")
		format      = flag.String("format", "text", "text, json, junit or github")
		failOn      = flag.String("fail-on", "error", "error, warn or none")
		minScore    = flag.Float64("min-score", 0, "fail pages whose shape score is below this percentage")
		crawl       = flag.String("crawl", "", "crawl this site (scheme://host) instead of checking the pages given")
		maxPages    = flag.Int("max-pages", 0, "stop a crawl after about this many pages")
	)
	flag.Parse()

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()

	spec, err := check.Load(*specDir)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	opts := check.Options{GroupHeader: *groupHeader, FailOn: *failOn, MinScore: *minScore}

	var res *check.Result
	if *crawl != "" {
		res, err = check.Crawl(ctx, spec, check.Site{BaseURL: *crawl, MaxPages: *maxPages}, opts)
	} else {
		res, err = check.Pages(ctx, spec, flag.Args(), opts)
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	if err := res.Write(os.Stdout, *format); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	os.Exit(res.ExitCode())
}
```

### Run your program

```sh
go run ./cmd/sitecheck -spec spec -group-header x-next-js-app \
  https://staging.example.com/ https://staging.example.com/product/1

# crawl a whole site, one cycle - keep the load in mind, it is as fast as the site allows
go run ./cmd/sitecheck -spec spec -crawl https://staging.example.com -max-pages 500

# a binary you can copy around
go build -o sitecheck ./cmd/sitecheck
./sitecheck -spec spec -format json https://staging.example.com/ > report.json
```

Reports, exit codes and the failing flags are the ones described above.

## In a pipeline

```yaml
- uses: actions/checkout@v4
- uses: actions/setup-go@v5
  with: {go-version-file: go.mod}
- name: check the preview
  run: |
    go install github.com/foomo/walker/go/cmd/validator@v0.1.0-alpha.1
    validator validate --spec spec --group-header x-next-js-app --format github "$PREVIEW_URL/" "$PREVIEW_URL/product/1"
# or, with your own program: go run ./cmd/sitecheck -spec spec -format github ...
```

## In a Go test

```go
func TestStaging(t *testing.T) {
	spec, err := check.Load("spec")
	if err != nil {
		t.Fatal(err)
	}
	res, err := check.Pages(context.Background(), spec,
		[]string{url + "/", url + "/product/1"}, check.Options{GroupHeader: "x-app"})
	if err != nil {
		t.Fatal(err)
	}
	for _, failure := range res.Failures() {
		t.Error(failure)
	}
}
```

`Options.Client` takes your own `*http.Client` for `Pages`: a token, a proxy, or a
`RoundTripper` that calls your handler directly, so a unit test needs no port.

## Reference

`check.Load(dir)`, `check.Pages(ctx, spec, targets, opts)`,
`check.Crawl(ctx, spec, site, opts)`. A `Result` has `Pages` (each with `Findings`,
a shape `Score`, `State`, `Failed`), `ExitCode()`, `Failed()`, `Summary()`,
`Failures()` and `Write(w, format)`; `Hosts` has the host results. `Options` also
takes `RootCAs` and `Dial` for the host checks. `Page.Passed` and `Host.Passed` are
the ids of the checks that ran and found nothing, `PassedChecks` the same with their
tags (`check.Check{ID, Tags}`); `res.WriteColor(os.Stdout)` prints the
colored text report for a terminal. Go doc has the rest: `go doc
github.com/foomo/walker/go/check`.

`Options.Auditor` serves the `web-vitals` rules: `check.Lighthouse(name)` returns an `Auditor` that runs the Lighthouse CLI (a path or a name on `PATH`; empty or `auto` looks at `$LIGHTHOUSE_BIN`, then `PATH`), or implement `check.Auditor` yourself. Without one those rules fail, they do not pass unchecked. `Page.Vitals` holds what the `web-vitals` and `ttfb` rules measured. Both are additions to the v0 API, nothing existing changed. See `docs/web-vitals.checks.yaml`.

The library logs through the default `log/slog` logger, at info level, and never
prints. Silence or redirect it with `slog.SetDefault`.

## Good to know

- A target of `Pages` that is not 2xx html is an error (`2`), because you listed it.
  To check a 404 page or an asset, list it under `probes`.
- `Crawl` always skips TLS verification and sends no custom headers, like walker
  itself. `Pages` verifies TLS unless `Options.Insecure` is set.
- `Crawl` honors `robots.txt` for the agent (default `foomo-walker`); `Site.IgnoreRobots`
  turns that off. `MaxPages` is approximate.

## Planned

- **`check.LoadFS`** for a spec compiled into the program with `//go:embed`.
- A release workflow entry for the `validator` binary with the new flags, and the
  first alpha tag (`go/v0.1.0-alpha.1`).
- An automatic `http://` probe per host, so the redirect rule needs no listed
  `http://` url.
