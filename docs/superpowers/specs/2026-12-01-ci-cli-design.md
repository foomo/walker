# Walker in CI: a shape-checking CLI

## Intent

Walker's semantic shapes describe what a page of a group must look like. Today
they are checked in two places: by the running walker (crawl cycles, metrics,
the macOS app) and by `go/cmd/validator` (one page, text output). The user wants
the same check in CI: point a pipeline at the shapes (a shape root kept in the
site's repository) and fail the build when pages of a preview or staging
deployment break them - the shapes are written once and reused by the
crawler, the app and CI.

## Goals

- A CLI for CI that validates pages against a shape root and sets the exit code.
- Two modes: a fixed list of pages (`validate`) and a one-shot crawl of a
  deployment (`crawl`) driven by a normal walker config.
- Output CI systems can show: text, JSON, JUnit XML, GitHub annotations.
- Configurable failure: findings of a severity, a minimum score per page.
- Easy to get into a pipeline: static release binaries, a validator-only
  container image, copy-paste CI snippets.
- No second implementation of the shape engine: the CLI uses `semanticshape`
  and `crawler` as they are.

## Non-goals

- A TypeScript implementation or port. An npm wrapper around the Go binary is
  possible later, not part of this work.
- Gating on broken links, status codes, performance or SEO data that walker
  also collects. CI gates on shape findings only (first version).
- Fetching shapes from a git URL or registry. CI checks the repository out;
  the CLI reads a directory.
- A baseline or allowlist of known findings.
- A public Go API. Everything stays in `go/internal/`.

## Anti-goals

- A crawl that takes a preview host down. Defaults stay at the config's
  `concurrency` (2 unless set), and the docs say so.
- Breaking existing users of `validator <shape-root> <group> <url|file>`, which
  the Dockerfile ships and the exit codes of which (1, 2, 3) are a contract.

## Constraints

- All Go code is one module in `go/`; packages in `go/internal/`; log through
  `log/slog`, `fmt` only for program output (CLAUDE.md).
- `crawler` keeps its actor-style core; no shared state, no new fields read from
  outside `scrapeloop`. Prefer to need no crawler change at all (see below).
- `config.Get` resolves `shaperoot` relative to the config file; keep that.
- A page's group comes from the response header named by `groupheader`.
- Comments only where the code cannot say it (user's global rule).

## Approaches

1. **Extend the Go validator** with multi-page validation, group detection,
   report formats and thresholds.
2. **A one-shot crawl mode** in the same binary, reusing walker's config and
   crawler.
3. A TypeScript port or an npm wrapper.

Chosen: 1 and 2 together, in one Go binary. 1 alone needs a hand-kept page
list; 2 covers a whole site but needs 1's formats and thresholds, so 1 is built
first and 2 sits on top of it. 3 is dropped: porting the shape compiler,
matcher and outline extractor means two engines to keep in sync, and a wrapper
only matters for Node-only pipelines, which nobody has asked for.

## Design

### The binary (my call)

Keep the binary and package name `validator` (`go/cmd/validator`), because the
Dockerfile already ships `/validator`. It gets subcommands:

- `validator validate [flags] <url|file>...` - new.
- `validator crawl [flags] <config.yaml>` - new.
- `validator <shape-root> <group> <url|file>` - the legacy form keeps working
  with its current output and exit codes; when the first argument is not a
  subcommand it takes this path. Implemented by calling the same code as
  `validate` with `--shape-root`, `--group`, text format.

### Shared core (new package `internal/ci`, my call on the name)

- `PageResult`: URL, HTTP status, group, shape, `*semanticshape.Report`,
  load or validation error.
- Evaluation: a page fails when it has an error (could not load, no shape for
  its group) or its report breaks the failure policy.
- Policy flags: `--fail-on error|warn|none` (default `error`),
  `--min-score <percent>` (default off), applied per page.
- Formatters, each a function from `[]PageResult` to a writer: `text` (the
  existing `Report.Print` per page plus a summary), `json` (stable, documented
  shape: one object per page with findings, score, penalty), `junit` (a test
  case per page, a failure per page that breaks the policy, findings in the
  message), `github` (`::error`/`::warning` workflow commands; `file` and
  `line` taken from the finding's `Source`, which is the shape file and line, so
  the annotation lands on the shape rule in the PR; findings without a
  resolvable source become annotations without a file).
- `--format` and `--output <path>` (default stdout). Several formats at once
  (`--format text --format junit --output junit=report.xml`) is left to the
  builder; one format per run is the minimum.
- Exit codes keep their meaning: 0 ok, 1 usage or shape-root lint errors, 2 a
  page could not be loaded or the crawl could not start, 3 policy broken.

### `validate`

- Shape root: `--shape-root <dir>` (required), loaded with `LoadRoot`; lint
  errors are printed one per line and exit 1, as today.
- Targets: URLs or files as arguments, plus `--list <file>` (one per line,
  `#` comments, blank lines ignored).
- Group: `--group <name>` applies to all targets; otherwise, for a URL, the
  value of the response header named by `--group-header` (flag; the page's
  header, empty means no group), for a file the `--group` is required or the
  shape root's default shape is used. A page whose group has no shape and no
  default is an error result (exit 2 class), not a pass.
- Fetching: `--agent` (user agent, default `foomo-walker`), a timeout
  (default 30 s), a few `--header 'K: V'` flags for preview environments behind
  a token. Non-200 is a load error. Redirects are followed. TLS verification is
  off for the crawler today; for `validate` it stays on unless `--insecure`
  (my call).
- Pages run in parallel with a small bound (`--concurrency`, default 4).

### `crawl`

- Input: a walker config (`config.Get`): `target`, `ignore`, `ignorequerieswith`,
  `ignoreallqueries`, `depth`, `paging`, `concurrency`, `agent`, `usecookies`,
  `ignorerobots`, `groupheader`, `shaperoot` are all honoured as walker does.
- Overrides for pipelines: `--base-url <url>` replaces the target's base URL
  (the preview deployment; the paths stay), `--shape-root <dir>` replaces
  `shaperoot`, `--concurrency <n>`, `--group-header <name>`. Interval and
  offset are ignored.
- One cycle: `crawler.New(nil)`, `Walk(conf, nil, nil, nil, nil)`, receive the
  first status from the returned channel, `Stop()`, convert its results to
  `PageResult`s using each result's `ValidationReport`, `ValidationError`,
  `Code`, `Error` and `Group`. This needs no crawler change, because the loop
  only restarts after delivering the status; the builder must confirm that a
  `Stop()` right after the first status leaves no goroutine or request behind.
- Progress goes to stderr through `slog` (page count every few seconds) so a
  long crawl does not look hung; results go to the chosen format.
- Which crawled pages fail (my call): the start paths must load with 200,
  otherwise exit 2. Any other page that does not load (network error, non-200)
  is listed as "skipped" with its reason and never fails the run; gating on
  broken links is a non-goal. A page is validated against its group's shape, or
  the shape root's default shape when it has no group, as walker does. A page
  without a group and without a default shape is skipped too. A page with a
  group that has no shape fails (a typo in a header or a missing shape file).
  "Skipped" is a third state next to pass and fail: formatters list it, the
  summary counts it, JUnit reports it as skipped.
- A page cap (`--max-pages`) as a safety net for runaway crawls: how it stops the
  crawl is left to the builder (it must not need shared state in `scrapeloop`).

### Distribution

- Cross-compiled static binaries (linux, macOS, windows; amd64 and arm64) built
  by a release workflow on `go/v*` tags and attached to the GitHub release.
  `.github/workflows` does not exist yet; it gets this one workflow.
- `go install github.com/foomo/walker/go/cmd/validator@<tag>` keeps working
  and is documented.
- A validator-only image next to the existing one (a second Dockerfile target),
  so a pipeline does not pull the crawler and demo shapes.
- Docs: a "Walker in CI" section in `README.md` with a GitHub Actions and a
  GitLab CI snippet for both modes, and the exit codes and formats; the
  validator line in `CLAUDE.md`'s command list is updated.

### Tests

- `validate` and `crawl` against the demo shop through its handler on an
  `httptest.Server` (same fixtures as the crawler and service tests): a clean
  page, a page with an error finding, an unknown group, a non-200, a legacy
  invocation.
- Golden files per formatter.
- Policy: `--fail-on` and `--min-score` combinations decide the exit code.

## Further calls made after the builder check (mine)

- Exit-code precedence: 2 beats 3. Load errors (`validate` targets that do not
  load, a crawl that cannot start, start paths that fail) always exit 2, whatever
  `--fail-on` says. `--fail-on none` still prints every finding but never exits
  3.
- `--min-score` is `Report.Percent()` of the page (root points over root max),
  per page, not per component. A page whose max is 0 is exempt. Score and
  penalty stay separate.
- `--max-pages` reached: the crawl stops, the run prints that it was truncated
  and exits 2. A truncated crawl never passes silently.
- `crawl` does not verify TLS, like walker itself; documented. `validate`
  verifies unless `--insecure`.
- Authentication for `crawl` against protected previews: see the open question
  below.

## Decided without an answer (my call)

- `crawl` sends no custom headers in the first version: the crawler supports
  only cookies and an agent, and headers would mean a crawler change (a headers
  map in `config.Config`, applied by the client pool). `validate` has
  `--header`. Headers for `crawl` are a follow-up.

## Left to the builder

- Package layout and names inside `internal/ci`; flag parsing library (the
  standard `flag` package is fine, subcommand dispatch by hand).
- Exact JSON schema, as long as it is documented and stable.
- How to stop a crawl at `--max-pages`; whether to allow several formats per run.
- Release tooling (goreleaser or a plain workflow with `go build`).
- GitLab CI snippet details.
