# Regression Arena

Run `./branchmind benchmark` for JSON and Markdown under the local evidence directory. Report format v2 retains the four address builds and adds a versioned component matrix. A combined exit 4 means a comparison was inconclusive. GNU Make reports a nonzero recipe as an error. Use `node packages/benchmarks/arena.ts` for the standalone component report and `make test-arena` for the discovery and scoring regressions.

## Method and observation

All seven fixture families are original synthetic cases. The address demo uses autonomous input and response scheduling. The other six model reordered options, dialog focus, leap-day handling, wizard step progression, cart totals and duplicate writes after reconnect. Each has a base, broken, corrected and cosmetic build. Only literal local documents and declared HTTP receipts are allowed. Reconnect is a Chromium offline/online transition with an in-memory queue. There is no service worker.

The benchmark oracle owns the labels and fixed paths. The generic explorer generates clicks from discovered controls and compares paired outputs. A seeded random frontier uses the same grammar. Both methods get 10 paired states, 64 transitions, depth 4, two MiB and 20 seconds per case. The fixed script gets the same ceiling and only visits the reference path. Each confirmation replays three times from fresh state. A positive requires the expected observation pair. A clean autonomous control requires graph exhaustion and a correct reference observation. Review, error, baseline failure, wrong signature and incomplete are distinct outcomes.

On 2026-12-21 with Ubuntu 26.04 amd64, Node 26.15.1 and Chromium 161.0.8219.4, [seed 42](results.json) took 35.867 s for 72 component trials including 42 ms cold start. Peak Node RSS reached 241368 KiB, excluding the browser. The table uses nearest-rank percentiles over all 24 trials per method.

| Strategy | Confirmed | Clean | Benign alarms | Stable replays | Transitions | p50 / p95 / p99 ms |
|---|---:|---:|---:|---:|---:|---:|
| Priority | 6/6 | 18/18 | 0/6 | 18/18 | 141 | 482 / 1182 / 1283 |
| Random | 6/6 | 18/18 | 0/6 | 18/18 | 141 | 467 / 1169 / 1248 |
| Fixed script | 6/6 | 18/18 | 0/6 | 18/18 | 98 | 164 / 984 / 1018 |

The address comparison independently found the intended defect in 2034 ms. Its three autonomous controls stopped at the 12-state limit and were correctly reported incomplete. The eight scripted address comparisons have separate assertions in `make test-integration`. The component matrix uses small graphs and a shared browser process. Repeated measurements of these same cases provide no estimate of historical recall or the benefit of prioritization in large applications. Historical cases, held-out examples and multiple browser engines remain unverified.
