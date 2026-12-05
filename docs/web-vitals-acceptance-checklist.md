# Core Web Vitals acceptance checklist

A project-neutral set of verifiable criteria for LCP, INP and CLS. Fill in the
parameters, agree the fixture set once, then every item is a pass or a fail.

## Parameters

Set these before the first measurement. The defaults are the "good" thresholds
Google publishes for the 75th percentile.

| Parameter | Default | Used by |
|---|---|---|
| `LCP_MAX` | 2.5 s | LCP.1, FIELD.2 |
| `LCP_WORST_RUN` | 4.0 s | LCP.1 |
| `INP_MAX` | 200 ms | INP.3, FIELD.2 |
| `TBT_MAX` | 200 ms | INP.1 |
| `TASK_MAX` | 150 ms | INP.2 |
| `CLS_MAX` | 0.1 | CLS.1, FIELD.2 |
| `TTFB_P75_MAX` | 800 ms | LCP.4 |
| `RUNS` | 5 | M.1 |
| `POST_LAUNCH_WINDOW` | 48 h | REG.2 |
| `FIELD_WINDOW` | 28 days | FIELD.2 |

**Fixture set.** Every item below is checked against one fixed list of
representative URLs, versioned and agreed with whoever signs off. It covers
each page type of the site (for example home, listing at each depth, filtered
listing, brand or topic page, detail page, search results, paginated listing)
in every language or locale variant. One example per type is not enough.

## What the numbers mean

- **INP cannot be measured by a navigation audit.** It is the latency of real
  interactions across a page's life. A navigation run loads the page and
  touches nothing, so there is nothing to measure. The INP figure at the top of
  a PageSpeed Insights report is field data (CrUX), not a result of the
  Lighthouse run below it, and it does not exist for a staging URL. INP keeps
  its threshold; only its source changes. Before launch: Total Blocking Time and
  long-task analysis in the navigation run, plus a scripted user flow that
  reports INP for the scripted interactions. After launch: field data.
- **One tool is the gate.** Lighthouse CI (or the Lighthouse CLI with the same
  settings) decides pass or fail. PageSpeed Insights applies different
  throttling, so its numbers are not comparable; use it for cross-checks only,
  never as the basis of a pass or fail.
- **CrUX is Chrome only.** Check the browser and OS distribution of the site's
  real audience. Where Chromium browsers are a minority, a green CrUX report
  does not show the site performs well for most users, and INP does not exist
  outside Chromium at all.

## M. Measurement setup (prerequisite for everything below)

- [ ] **M.1 Documented and reproducible.** Written down before the first
  measurement and not changed afterwards without a version note: tool and
  pinned major version; mobile profile (default mobile emulation, simulated
  throttling) and desktop profile; `RUNS` runs per URL, median reported; how
  the cache is warmed; the location it runs from. Verify: the configuration
  file is attached. Pass: documented, pinned, and a second person reproduces
  the numbers.
- [ ] **M.2 The environment is production-equivalent where it matters.** CDN
  and edge cache active with the production configuration, image delivery as in
  production, and content of a realistic size on the measured listing pages
  (a full grid, not three items). Verify: a written comparison. Pass: each item
  confirmed, or each deviation listed with its expected effect on the numbers.
- [ ] **M.3 The whole fixture set is measured.** Every page type, in every
  language. Verify: the target list of the measurement matches the fixture set.
  Pass: no listed page type or language missing.

## LCP

- [ ] **LCP.1 Median and worst run.** For every URL and both profiles: median
  LCP at most `LCP_MAX`, and no single run above `LCP_WORST_RUN`.
- [ ] **LCP.2 The right element.** The LCP element reported by the audit is the
  hero image or the main heading, not a consent layer, a late component or an
  injected banner. Pass: on every URL.
- [ ] **LCP.3 The LCP element is discoverable.** In the initial HTML the LCP
  element is not `loading="lazy"`, an image carries `fetchpriority="high"`, and
  it is preloaded in the `<head>`. Verify: an HTML check, no measurement
  needed. Pass: 0 deviations.
- [ ] **LCP.4 Server response.** Over 20 warm-cache requests, TTFB at the 75th
  percentile is at most `TTFB_P75_MAX`, per URL.

## INP (lab proxy before launch, field after)

- [ ] **INP.1 Blocking time.** Median Total Blocking Time at most `TBT_MAX` on
  the mobile profile, per URL.
- [ ] **INP.2 Long tasks.** No single main-thread task above `TASK_MAX` during
  page load. Pass: 0 tasks.
- [ ] **INP.3 Scripted interactions.** For the three interactions used most on
  each page type (for example open the main navigation, apply a filter, add to
  cart), a scripted user flow in timespan mode on the mobile profile reports
  INP of at most `INP_MAX`. Verify: the flow script is in the repository and
  runs in CI next to the navigation audits. Pass: at most `INP_MAX` per
  interaction per page type. An interaction that cannot be scripted is measured
  by hand in the Performance panel on a mid-range device of the audience's main
  platform, and the trace is attached.

## CLS

- [ ] **CLS.1 Median.** Median CLS at most `CLS_MAX` on both profiles, per URL.
- [ ] **CLS.2 Reserved space.** Every `img` and `video` in the initial HTML has
  explicit `width` and `height` or a CSS `aspect-ratio`. Verify: a crawl of the
  fixture set. Pass: 0 elements without reserved space.
- [ ] **CLS.3 Nothing injected above rendered content.** After first paint no
  element is inserted above content that is already there: not a consent layer,
  a promotional banner or a personalised component. Verify: filmstrip plus
  layout-shift attribution. Pass: 0 shifts attributable to late-injected
  content.

Templates are expensive to change after launch, so CLS.2 and CLS.3 belong
before launch even where the field measurement comes later.

## FIELD. Search Console and CrUX

- [ ] **FIELD.1 Set up before launch.** The Search Console property is verified
  for the new site with access for the people who need it, the Core Web Vitals
  report is reachable, and where properties are split by language or folder,
  every one exists.
- [ ] **FIELD.2 After `FIELD_WINDOW`.** The CrUX 75th percentile for mobile is
  in the "good" range for LCP, INP and CLS per page-type group (`LCP_MAX`,
  `INP_MAX`, `CLS_MAX`). A post-launch target, not a launch blocker.
- [ ] **FIELD.3 The coverage limit is written down.** The ticket states that
  CrUX covers Chrome users only and what share of the real audience that is, and
  records a decision on whether the gap is closed by a lightweight RUM
  measurement (TTFB, FCP and a custom "hero rendered" mark per browser family,
  all of which work outside Chromium). Either answer is acceptable and neither
  blocks launch; the decision must be explicit. Pass: limitation documented,
  decision recorded.

## REG. Regression

- [ ] **REG.1 The gate is in the release pipeline.** The measurement from M.1
  fails the build when a measured URL exceeds its threshold. Pass: the step is
  active and one deliberately failing run (a threshold set below the current
  value) is demonstrated.
- [ ] **REG.2 Production is re-verified.** Within `POST_LAUNCH_WINDOW` after
  launch the same configuration runs against production and the results are
  attached. Pass: run executed, results attached.
