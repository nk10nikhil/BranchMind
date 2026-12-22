# Regression Arena

Run `./branchmind benchmark` for JSON and Markdown under the local evidence directory. Report format v3 includes separate address and component matrices for all three strategies. The four priority address rows remain available in `results`. The v3 byte count measures cumulative serialized paired traces. Earlier versions measured the size of the final report. A combined exit 4 means a comparison was inconclusive. GNU Make reports a nonzero recipe as an error. Use `node packages/benchmarks/arena.ts` for the standalone component report and `make test-arena` for the discovery and scoring regressions.

## Method and observation

All seven fixture families are original synthetic cases. The address demo uses autonomous input and response scheduling. The other six model reordered options, dialog focus, leap-day handling, wizard step progression, cart totals and duplicate writes after reconnect. Each has a base, broken, corrected and cosmetic build. Only literal local documents and declared HTTP receipts are allowed. Reconnect is a Chromium offline/online transition with an in-memory queue. There is no service worker.

The benchmark oracle owns the labels and fixed paths. The generic explorer generates clicks from discovered controls and compares paired outputs. A seeded random frontier uses the same grammar. Both methods get 10 paired states, 64 transitions, depth 4, two MiB and 20 seconds per case. The fixed script gets the same ceiling and only visits the reference path. Each confirmation replays three times from fresh state. A positive requires the expected observation pair. A clean autonomous control requires graph exhaustion and a correct reference observation. Review, error, baseline failure, wrong signature and incomplete are distinct outcomes.

On 2026-12-21 with Ubuntu 26.04 amd64, Node 26.15.1 and Chromium 161.0.8219.4, [seed 42](results.json) took 35.867 s for 72 component trials including 42 ms cold start. Peak Node RSS reached 241368 KiB, excluding the browser. The table uses nearest-rank percentiles over all 24 trials per method.

| Strategy | Confirmed | Clean | Benign alarms | Stable replays | Transitions | p50 / p95 / p99 ms |
|---|---:|---:|---:|---:|---:|---:|
| Priority | 6/6 | 18/18 | 0/6 | 18/18 | 141 | 482 / 1182 / 1283 |
| Random | 6/6 | 18/18 | 0/6 | 18/18 | 141 | 467 / 1169 / 1248 |
| Fixed script | 6/6 | 18/18 | 0/6 | 18/18 | 98 | 164 / 984 / 1018 |

## Address selection

The earlier v2 probe found the intended defect in 2034 ms and reported the three controls incomplete. Repeating its general editing search with 12 states left 57 pending edges per clean case. That result remains inconclusive. Repeated edits, clearing, tabbing, escape, clock changes and submission during a pending response are outside the finite benchmark below. The broader engine still explores these actions and reports budget exhaustion honestly.

The v3 profile `address-selection-v1` asks whether the last distinct query determines the selection once responses settle. Each declared input value may be used once. Both edit orders, single edits and every causal delivery interleaving are eligible. A user may then click an option or submit via the keyboard. The search generates available actions on both sides using their live controls and pending requests. It disables deduplication to preserve distinct histories.

For either starting query, outcomes include a single fill, a second edit after delivery, and two overlapping edits with responses delivered in either order. Two starting queries times four schedules times two submission methods give 16 independent sink checks. A clean autonomous result requires a fully drained frontier, the reference path, all 16 terminal paths, one valid HTTP 200 selection per side for each path, a baseline matching the latest query and no semantic differences. An independent oracle checks coverage after each observation. The fixed script exercises only its single inverted reference path. The eight scripted comparisons also have separate assertions in `make test-integration`.

All three methods have a limit of 64 paired states, 384 transitions, depth 8, four deliveries per prefix, 60 seconds and two MiB per case. The two autonomous strategies must complete all 43 prefixes and 168 replay transitions on each clean build. A positive stops search on the first observed violation, preserving the remaining frontier count, then uses the same three-attempt confirmation and reduction as the engine.

### Measured results

On 2026-12-21, the v3 CLI benchmark exited 0 for 84 synthetic trials at seed 42 on the same toolchain. Each of the three methods confirmed all seven intended mismatches and completed 21 clean comparisons, with 21 stable confirmation replays each. The following observations cover only the 12 address trials. These are wall times from a shared development workstation with other tests running.

| Method | Base ms | Fixed ms | Cosmetic ms | First mismatch ms | Broken total ms | Broken transitions including reduction |
| --- | ---: | ---: | ---: | ---: | ---: | ---: |
| Priority | 5688 | 5102 | 4963 | 811 | 2078 | 75 |
| Random | 5349 | 5885 | 6863 | 2334 | 3585 | 127 |
| Fixed script | 151 | 152 | 147 | 180 | 1697 | 59 |

Both autonomous methods completed every expected terminal on all three controls with zero remaining edges, depth stops or untested deliveries. Priority and random repeated the address matrix at seed 137 with the same classifications and 6/6 stable confirmation replays. To rerun these eight trials from the repository root, use the pinned Node binary and the sandboxed Chromium installation.

```sh
node --input-type=module - <<'JS'
import { runArena, arenaExitCode } from "./packages/benchmarks/arena.ts";
const report = await runArena(undefined, ["priority", "random"], 137, "address-selection-v1");
console.log(JSON.stringify(report));
process.exitCode = arenaExitCode(report);
JS
```

The component matrix uses small graphs and a shared browser process. Repeated measurements of these same cases provide no estimate of historical recall or the benefit of prioritization in large applications. Historical cases, held-out examples and multiple browser engines remain unverified.

## Normalization v2 regression run

On 2026-12-22 at 636cf13, `./branchmind benchmark` produced [84 raw trials](results-normalization-v2.json) at seed 42 on Linux amd64, Node 26.15.1 and Chromium 161.0.8219.4. Three strategies each encountered the same seven deliberately broken variants. Each confirmed all seven and passed 21 controls. Across strategies 63 of 63 confirmation replays were stable. No wrong signatures, false alarms, misses, inconclusive results or execution errors were recorded. These seven examples cannot establish historical recall or reliability for customer applications.

| Strategy | Address transitions | Six other families, transitions | Address first mismatch, ms | Other families p50 / p95 / p99, ms |
|---|---:|---:|---:|---:|
| Priority | 579 | 142 | 848 | 653 / 1816 / 2309 |
| Random | 631 | 141 | 2583 | 684 / 1685 / 1885 |
| Fixed reference | 77 | 98 | 136 | 201 / 1284 / 1300 |

Each transition total includes all four variants. Address trials took 41,409 ms and component trials 49,131 ms. A clean release rehearsal shared the machine, so differences in latency from the earlier run cannot be attributed to the normalization change. The reference has the answer path supplied beforehand. Only the other two strategies discover paths.
