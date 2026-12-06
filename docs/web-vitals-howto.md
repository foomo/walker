# Checking Core Web Vitals with Lighthouse

How to use walker in a project to put a budget on the Core Web Vitals of a few
pages, run it on your machine and in CI, and run the browser headless. The rules
are `web-vitals` (the Lighthouse CLI on the pages you select) and `ttfb` (the
server response time, plain HTTP, no browser); `docs/web-vitals.checks.yaml` has
examples, and `docs/web-vitals-acceptance-checklist.md` is a project-neutral list
of the criteria they serve.

## What the rules do

For every page a `web-vitals` rule selects, walker starts the Lighthouse CLI (one
audit at a time, `runs` times), reads the report, and fails when a budget is
broken:

| Finding | Means |
|---|---|
| `LCP 3.4s, at most 2.5s (mobile)` | the median LCP of the `runs` audits is over `max-lcp` (same for `FCP`, `TBT`, `CLS`, `performance score … at least …`) |
| `LCP 9s in the slowest of 5 runs, at most 4s (mobile)` | `max-lcp-worst`: one run, not the median, was too slow |
| `longest task 210ms, at most 150ms (mobile)` | `max-task`: a main-thread task of any run was too long |
| `LCP element div (…) is not one of img, h1` / `… matches forbidden "consent"` | `lcp-element`: the largest paint is not the hero image or heading, but a consent layer or a late component |
| `layout shift 0.08 from #promo-banner matches forbidden "banner"` | `forbid-shift`: a named element shifted the layout |
| `lighthouse 11.7.1 ran, the rule wants major version 13` | `lighthouse-major` does not match the installed Lighthouse |
| `lighthouse output has no long-tasks audit` | this Lighthouse did not report the audit a budget needs |
| `cannot run: … which takes --lighthouse` | there was no Lighthouse; a rule that cannot run fails, it never passes unchecked |
| `lighthouse: request failed: … NO_FCP: …` | Lighthouse could not measure the page (nothing painted, the page did not load) |

A `ttfb` rule sends `requests` plain requests per page (after `warmup` requests
that are not counted), each on a fresh connection, one after the other, and fails
when the `percentile` of the time to the response headers is over `max-ttfb`:
`TTFB p75 920ms over 20 requests, at most 800ms`.

INP cannot be measured by a navigation audit: it needs real interactions. `max-tbt`
and `max-task` are the lab proxies; a scripted Lighthouse user flow or field data
(CrUX) are the real thing and not part of walker.

## 1. Install

Where the validator runs (your machine and the CI job):

```sh
npm install -g lighthouse@13     # or @12; needs a current Node LTS
lighthouse --version
```
and a Chrome or Chromium (any that knows `--headless=new`, Chrome 109 or newer).
Pin the Lighthouse major version, with the same `lighthouse-major` in the rule:
other majors report other audits and score differently, so numbers of two majors
cannot be compared. Walker reads Lighthouse 12 and 13. The element of the largest
paint (`lcp-element`) comes from the audit `largest-contentful-paint-element` in
12, which 13 removed, and from the node of `lcp-breakdown-insight` in 13.

Walker finds Lighthouse with `--lighthouse <path>`, or with `--lighthouse auto`,
which takes `$LIGHTHOUSE_BIN` and then `lighthouse` on the `PATH`. It never falls
back to `npx`, which would download code during a run. Without `--chrome`,
Lighthouse looks for its own Chrome (`$CHROME_PATH`, then the usual places);
`--chrome <path|auto>` names the one it must use (`auto` takes `$CHROME_BIN`, then
the usual names).

## 2. Write the rules

In the `checks.yaml` of your spec directory (see the README, "Walker in CI"):

```yaml
rules:
  - id: home-vitals-mobile
    tags: [web-vitals]
    type: web-vitals
    when: {url: '^https://www\.example\.com/$'}   # which pages
    form-factor: mobile                            # or desktop
    runs: 5                                        # audits per page, the median counts
    lighthouse-major: 13
    max-lcp: 2.5s
    max-lcp-worst: 4s
    max-cls: 0.1
    max-tbt: 200ms
    min-score: 90
    lcp-element: {allow-tags: [img, h1], forbid: ['consent|cookie']}

  - id: server-response
    tags: [web-vitals]
    type: ttfb
    sample: 3
    max-ttfb: 800ms
```
- One of `sample` and `when.url` is required: an audit takes 20 to 40 seconds and
  `ttfb` sends 20 requests per page, so an unbounded rule over a crawl is a lint
  error. `group-by` with `sample` picks pages per group (one listing per language).
- A rule has one form factor. For mobile and desktop write two rules; rules that
  select the same page with the same form factor and `send-headers` share their
  audits, so splitting the budgets over several rules costs nothing extra.
- `desktop` runs Lighthouse with `--preset=desktop` (its desktop throttling and
  screen), `mobile` with the default mobile emulation.
- Budgets: `max-lcp`, `max-fcp`, `max-tbt`, `max-cls`, `min-score` judge the median;
  `max-lcp-worst`, `max-task`, `lcp-element` and `forbid-shift` look at every run.
  At least one is required.
- Lighthouse numbers vary from run to run. `runs: 1` flaps near a budget; 3 to 5
  is usual.
- `ttfb` rules are cheap and run first; they do not need Lighthouse or Chrome.

## 3. Run it locally

```sh
# a page of your running dev server
validator validate --checks checks.yaml --tag web-vitals \
  --lighthouse auto --base-url http://localhost:3000 --insecure /

# a list of pages, a preview deployment, the report kept as json
validator validate --spec spec --tag web-vitals --lighthouse auto \
  --agent "Mozilla/5.0 (Linux; Android 11; Pixel 5) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/126.0 Mobile Safari/537.36" \
  --base-url https://preview.example.com --list fixtures.txt \
  --format json --output vitals.json

# only the server response time: no Lighthouse needed, if the `ttfb` rules carry
# a tag of their own (here `ttfb`) and the `web-vitals` rules do not share it
validator validate --spec spec --tag ttfb --base-url https://preview.example.com --list fixtures.txt
```
- `--lighthouse-timeout <duration>` is the longest one audit gets (default 3
  minutes); `--lighthouse-arg=<flag>` passes more flags to Lighthouse, one per use
  (for example `--lighthouse-arg=--throttling-method=devtools`; check that you
  compare like with like before you change it).
- `--agent` is the user agent of the audit. The default `foomo-walker` is not a
  browser, and a site may answer a bot differently: give an audit the user agent a
  visitor has.
- `--insecure` accepts any certificate (a local https server); `crawl` always does.
- The `vitals` of every measured page are in the JSON report (`lcpMs`, `cls`,
  `score`, `lcpElement`, `ttfbMs`, …), also when every budget holds: keep the
  file as a history. The text report prints one `vitals:` line per page.
- Local numbers are not CI numbers: a laptop with other work running is faster and
  noisier than a runner. Set budgets from runs on the machine that gates the build.
- `--tag` / `--skip-tag` select rules. Run `web-vitals` rules in their own step or
  job so the other checks do not wait for the audits.

## 4. Headless mode

Walker starts the Chrome that Lighthouse drives with `--headless=new`, always.
There is no window and no display needed, so no Xvfb on a server or in a container.

- In a container, or as root, Chrome refuses to start with its sandbox: add
  `--chrome-arg=--no-sandbox`. With a small `/dev/shm` (Docker's default is 64 MB)
  add `--chrome-arg=--disable-dev-shm-usage`. `--chrome-arg` goes to the Chrome of
  the audits and of the `rendered` rules alike.
- On recent Ubuntu runners the sandbox can be blocked by the system's user
  namespace rules; if Chrome fails to start there, `--no-sandbox` is the usual way.
- To watch a page instead, run Lighthouse by hand: `lighthouse <url> --view` opens
  a visible Chrome and the report in your browser. The validator has no switch for
  a visible window.

## 5. In CI

Lighthouse needs Node and Chrome next to the validator. GitHub Actions
(the Ubuntu runners have Chrome; the validator image of the `Dockerfile` has
neither Node nor Chrome, so use the binary):

```yaml
web-vitals:
  runs-on: ubuntu-24.04
  timeout-minutes: 30
  steps:
    - uses: actions/checkout@v4
    - uses: actions/setup-node@v4
      with: {node-version: 22}
    - run: npm install -g lighthouse@13
    - name: Install the validator
      run: |
        curl -fsSL -o validator https://github.com/foomo/walker/releases/download/go/vX.Y.Z/validator_linux_amd64
        chmod +x validator
    - name: Core Web Vitals
      run: |
        ./validator validate --spec spec --tag web-vitals \
          --lighthouse auto --chrome auto --chrome-arg=--no-sandbox \
          --base-url "$PREVIEW_URL" --list spec/fixtures.txt \
          --format json --output vitals.json
    - uses: actions/upload-artifact@v4
      if: always()
      with: {name: vitals, path: vitals.json}
```
A failed budget exits `3` and fails the job; `if: always()` still keeps the numbers.
One report format per run: `--format github` prints annotations instead (and the
numbers only in the log), `--format junit --output report.xml` feeds a test
report. Running the audits twice for two formats doubles the time.

GitLab CI:

```yaml
web-vitals:
  image: node:22-bookworm
  timeout: 30 minutes
  script:
    - apt-get update && apt-get install -y --no-install-recommends chromium curl ca-certificates
    - npm install -g lighthouse@13
    - curl -fsSL -o validator https://github.com/foomo/walker/releases/download/go/vX.Y.Z/validator_linux_amd64
    - chmod +x validator
    - ./validator validate --spec spec --tag web-vitals --lighthouse auto --chrome auto --chrome-arg=--no-sandbox --base-url "$PREVIEW_URL" --list spec/fixtures.txt --format junit --output vitals.xml
  artifacts:
    when: always
    paths: [vitals.xml]
    reports: {junit: vitals.xml}
```
Your own CI image, if you run in a container:

```dockerfile
FROM node:22-bookworm-slim
RUN apt-get update && apt-get install -y --no-install-recommends chromium ca-certificates \
 && rm -rf /var/lib/apt/lists/* && npm install -g lighthouse@13
COPY validator /usr/local/bin/validator
ENV CHROME_BIN=/usr/bin/chromium
```
- **Time.** The audits run one at a time, so a job takes about `pages × form
  factors × runs × 30 s`: 3 pages on 2 form factors with `runs: 5` is about 15
  minutes. Select few pages (`sample` per `group-by` group), set `timeout-minutes`,
  and keep the rules in their own job.
- **The same machine type every time.** Budgets are judged on a shared runner: the
  numbers move with its load. Gate on `runs: 5` medians and give the budgets a
  margin, or use a dedicated runner.
- **A private preview.** `--header 'Key: Value'` (a token, a bypass cookie) reaches
  Lighthouse only for a rule with `send-headers: true`, and then every origin the
  page loads from (scripts, fonts, analytics) sees it. Without it the audit
  measures whatever a visitor without the token gets: a login or consent page, not
  yours, and every budget may hold. Check that `vitals.lcpElement` is what you expect.
- **The gate.** To show that the step fails the build, run it once with a budget
  below the current value (`max-lcp: 100ms`): the exit code is `3`.
- **After launch.** Run the same rules against production with `--base-url`.

## 6. From Go

```go
spec, err := check.Load("spec")
auditor, err := check.Lighthouse("auto")
res, err := check.Pages(ctx, spec, urls, check.Options{
    Auditor: auditor, Agent: "my-ci", Headers: http.Header{"X-Preview": {token}},
})
for _, p := range res.Pages { fmt.Println(p.URL, p.Vitals) }
```
Without `Options.Auditor` a `web-vitals` rule fails, as on the command line.
`check.Crawl` takes the same option. `check.Lighthouse` uses the defaults of the
runner (3 minutes per audit, Lighthouse's own Chrome, no extra Chrome flags); to set
them, implement `check.Auditor` yourself.

## Check your setup once

The audit ids and the report shape the runner reads are tested against fixtures, and
against a real Lighthouse only on demand. Run this once where Lighthouse is
installed, and again after you change its major version:

```sh
# in a checkout of walker
cd go && WALKER_TEST_LIGHTHOUSE=1 go test ./internal/lighthouse -run TestRealLighthouse -v
```
It audits a small page as mobile and as desktop, and fails if the report lacks an
audit the rules need.

## Troubleshooting

| Symptom | Cause and fix |
|---|---|
| `lighthouse "…" not found, name one with --lighthouse or $LIGHTHOUSE_BIN` | not installed, or not on the `PATH` of the job; `lighthouse --version` first |
| `cannot run: … which takes --lighthouse` | the flag is missing; the rule fails instead of passing |
| `lighthouse … ran, the rule wants major version 13` | the installed major differs; install `lighthouse@13` or change the rule on purpose |
| `lighthouse: request failed: … NO_FCP` | the page painted nothing: a blank page, a block page, a redirect loop; open it with the same user agent and headers |
| `… exit status 1: … Chrome …` | Chrome did not start: `--chrome-arg=--no-sandbox` in a container or as root, `--chrome-arg=--disable-dev-shm-usage` with a small `/dev/shm`, or `--chrome` names a path that is not a browser |
| `timed out after 3m0s` | a slow page or a loaded runner; `--lighthouse-timeout 6m`, fewer pages |
| `lighthouse output has no … audit` | this Lighthouse does not report an audit a budget needs (Lighthouse reorganises audits between majors); pin `lighthouse-major` to 12 or 13, run the setup check above, and send the audit id if it is another one |
| the numbers differ between local and CI | different machine, load and network; compare runs on one machine only |
| `LCP 1s, at most 1s` | the finding rounds to the millisecond; the value is just over the budget |
