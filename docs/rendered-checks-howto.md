# Checking what scripts change, with Lightpanda

How to use walker in a project to find out whether the page a crawler gets
without scripts is the page a visitor sees after the scripts ran, and to run that
in CI with [Lightpanda](https://github.com/lightpanda-io/browser), a small headless
browser. The rule is `rendered`; `docs/raw-html.checks.yaml` has examples of it
next to the other checks on the raw html.

## What the `rendered` rule does

For every page it selects, walker requests the page twice: as the server sends it
(raw html, no script runs) and in the browser (the html after its scripts ran). It
reads the same values from both, with the `sources` of the rule, and fails when
they differ:

| Finding | Means |
|---|---|
| `h1 text: only exists after rendering: "…"` | the value is written by a script; a crawler that does not run scripts never sees it |
| `price text: in the raw html but not after rendering: "…"` | the server sends a value (a placeholder price) that the client replaces; the placeholder is what gets indexed |
| `a.tile href: 24 in the raw html, 48 after rendering` | with `expect: count`: the listing is completed by the client |
| `cannot run: … takes a browser (--chrome)` | there was no browser; a rule that cannot run fails, it never passes unchecked |
| `rendered page: request failed: …` | the browser failed on that page (see Troubleshooting) |

## 1. Install Lightpanda

Where the validator runs (your machine and the CI job):

```sh
brew install lightpanda-io/browser/lightpanda          # macOS, Linux with Homebrew
# or a binary from the nightly builds
curl -fsSL -o lightpanda https://github.com/lightpanda-io/browser/releases/download/nightly/lightpanda-x86_64-linux
chmod +x lightpanda && ./lightpanda version
```
`lightpanda-aarch64-linux`, `lightpanda-aarch64-macos` and `lightpanda-x86_64-macos` exist
as well. The Linux binaries are linked against glibc: use a Debian or Ubuntu
image, not Alpine. There is no Windows binary (use WSL).

Walker finds it with `--lightpanda <path>`, or with `--lightpanda auto`, which takes
`$LIGHTPANDA_BIN` and then `lightpanda` on the `PATH`. Walker starts every
Lightpanda process with `LIGHTPANDA_DISABLE_TELEMETRY` set; an environment that
already has the variable is left alone.

## 2. Write the rule

In the `checks.yaml` of your spec directory (see the README, "Walker in CI"):

```yaml
rules:
  - id: hydration-changes-nothing-on-pdp
    tags: [pdp]
    type: rendered
    when: {url: '^https://www\.example\.com/(?:de|fr|it)/p/'}   # which pages
    group-by: '^https://www\.example\.com/(de|fr|it)/'          # one group per language
    sample: 3                                                    # pages per group, 0 = all
    sources:
      - {select: 'h1', text: true}
      - {select: '[data-testid=price]', text: true, normalize: [number]}
      - {select: '[data-testid=availability]', text: true}
      - {select: '[data-testid=description]', text: true}

  - id: hydration-adds-no-tiles
    tags: [plp]
    type: rendered
    expect: count          # same number of values, not the same values
    sources:
      - {select: '[data-testid=product-tile] a[href]', attr: href}
```
- `sources` say what to compare: `text: true`, an `attr`, or `jsonld` keys (see
  `docs/raw-html.checks.yaml`). `normalize: [number]` reads `CHF 1'299.50` and
  `1.299,00 €` as the same number, `regex` keeps a capture group.
- Every page the rule selects costs two requests and one browser process. Select
  few pages (`sample` per `group-by` group), the pages of a type are alike.
- Choose selectors that the page has in both states. A selector that matches
  nothing in both passes: pair the rule with a `count` or shape rule that demands
  the element in the raw html.

## 3. Run it

```sh
validator validate --spec spec --tag pdp --lightpanda auto --render-wait 5s \
  --base-url https://preview.example.com --list pdps.txt
validator crawl walker.yaml --spec spec --tag plp --lightpanda auto --render-wait 5s \
  --base-url https://preview.example.com
```
- `--render-wait <duration>` is the longest time a page gets to run its scripts. Without it
  Lightpanda waits until the page is quiet, at most 5 s. Pages with analytics,
  polling or a kept-alive connection are never quiet and use the whole time:
  set it as low as the page's own scripts allow.
- `--lightpanda-arg=<flag>` passes more flags (one per use), for example
  `--lightpanda-arg=--wait-until --lightpanda-arg=done`; see `lightpanda fetch --help`.
- Request headers of `--header 'Key: Value'` (a token, a cookie) reach the
  browser as well, and `--agent` is its user agent. Lightpanda refuses any user agent
  that contains `Mozilla`, which includes the real Googlebot and GPTBot strings:
  the run fails with a message instead of using another agent. The default agent
  (`foomo-walker`) works.
- `--insecure` (and always in `crawl`) turns off TLS host verification in the browser.
- `--tag` / `--skip-tag` select rules: run `rendered` rules in their own CI step, so the
  other checks do not wait for the browser.
- `--chrome` and `--lightpanda` exclude each other.

Exit codes are those of the validator: 0 passed, 3 a finding broke the policy, 1 a
usage error (a binary that is not found, a rule file that does not lint).

## 4. In CI

GitHub Actions, as a step after the preview is deployed:

```yaml
- name: Install Lightpanda
  run: |
    curl -fsSL -o lightpanda https://github.com/lightpanda-io/browser/releases/download/nightly/lightpanda-x86_64-linux
    chmod +x lightpanda
    ./lightpanda version
- name: Rendered checks
  run: |
    ./validator validate --spec spec --tag pdp --tag plp --lightpanda ./lightpanda \
      --render-wait 5s --base-url "$PREVIEW_URL" --list spec/fixtures.txt --format github
```
`nightly` is the channel the Lightpanda README names, so the binary changes under
you: the `version` line in the log says which one ran when a result changes, and
a cached binary keeps a run reproducible. Use `ubuntu-24.04` or newer runners (glibc).

## 5. From Go

```go
spec, err := check.Load("spec")
renderer, err := check.Lightpanda("auto") // or check.Chrome("auto")
res, err := check.Pages(ctx, spec, urls, check.Options{Renderer: renderer, Agent: "my-ci"})
```
Without `Options.Renderer` a `rendered` rule fails, as on the command line. `check.Crawl`
takes the same option.

## Troubleshooting

| Symptom | Cause and fix |
|---|---|
| `lightpanda "…": executable file not found` | not installed, or `--lightpanda` names the wrong path; `./lightpanda version` first |
| `cannot execute: required file not found` | a glibc binary on Alpine or an old image |
| `lightpanda refuses a user agent that contains Mozilla` | `--agent` has a Mozilla string; use a name without it |
| every rendered page takes about the full wait | the page never goes quiet (keep-alive, analytics); lower `--render-wait` |
| `in the raw html but not after rendering` on many pages | the page may not run fully in Lightpanda, which implements only part of the web platform; run the same pages with `--chrome auto` before you believe it |
| `render …: exit status 1: …` | the last line of Lightpanda's stderr is in the message; try the page with `lightpanda fetch --dump html <url>` |

## Lightpanda or Chrome

Lightpanda starts fast and uses little memory, which suits a CI run over many
pages. It is not Chrome: a page that hydrates in Chrome can fail or render
partly in it, and Googlebot renders with Chrome. A sensible use is Lightpanda in
every pipeline and a run with `--chrome auto` over the same fixtures when its
findings are in doubt, or before a release. Findings that both report are real;
findings only Lightpanda reports are first a question about Lightpanda.
