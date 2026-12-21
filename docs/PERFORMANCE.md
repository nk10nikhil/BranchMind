# Performance

No measured capacity at baseline. Compare against section 11 of the specification with explicit denominators.

## Address fixture on Ubuntu 26.04 x64
2026-12-21 • Chromium 161.0.8219.4, seed 42, one browser pair at a time. One earlier v2 benchmark with a 12-state ceiling. Broken was confirmed in 2061 ms with 75 transitions. Base took 1374 ms, fixed 1301 ms and benign 1280 ms. All three reached the state ceiling and were inconclusive. Scripted controls completed independently. No false positive rate, historical recall, throughput or latency percentile can be inferred from this sample.

## Database profile
2026-12-21 • PostgreSQL 18.7, 128 MB shared buffers, 40 connections, private Unix socket. Run make profile in a disposable cluster. Two tenants each held 100,000 runs with five trigger-generated events per run. Fixture generation took 34.832 seconds and generated 1,535,125,904 WAL bytes. A single post-vacuum deep-cursor page under RLS took 0.237 ms using project_runs. Three events after sequence two took 0.059 ms using run_events_pkey. The empty recovery sweep took 0.017 ms and one buffer hit using open_job_deadlines. These are server-side EXPLAIN ANALYZE samples. The original sweep without migration 003 scanned 200,000 completed jobs, measured at 13.532 ms. Track write costs of the new partial index as the active queue grows. This profile excludes contention and API latency.

## Local browser replay load

[Raw samples](benchmarks/load.json) on 2026-12-21, Ubuntu 26.04 x64, 16 logical CPUs, one sandboxed Chromium browser, three batches per concurrency level. Run make load-test on Linux. The script checks available memory before each tier and uses fresh paired contexts and loopback synthetic sources. It stops after any failing batch. All 78 six-action inverted replays returned the two intended IDs and HTTP 200. Zero contexts were retained between batches. Cold browser launch was 56 ms.

| Concurrent pairs | Samples | p50 / p95 / p99 ms | Event loop p95 ms | Node CPU ms | Node peak KiB | Trace bytes |
|---:|---:|---:|---:|---:|---:|---:|
| 1 | 3 | 151 / 191 / 191 | 11.03 | 341 | 174676 | 19056 |
| 5 | 15 | 292 / 319 / 319 | 11.21 | 805 | 219220 | 95280 |
| 20 | 60 | 993 / 1032 / 1037 | 13.71 | 2542 | 295296 | 381120 |

Peak RSS is cumulative for Node and excludes renderer processes. Samples include fresh context setup, replay and teardown. This exercise excludes API admission, full discovery, VM startup, storage and network transfer. It does not establish sustained throughput, fairness or a hosted SLO. See the [separate seven-family benchmark](benchmarks/arena.md).

## Project history predicates
On 2026-12-21, make profile generated 200,000 runs and one million events under PostgreSQL 18.7, 128 MiB shared buffers. Single EXPLAIN ANALYZE samples with row security active on a 100,000-run project took 0.244 ms for a deep cursor, 0.103 ms for the latest 16 blocking runs by author and UTC day, and 43.299 ms for a literal substring that matched nothing. The latter examined all 100,000 project rows. Input limits, explicit search submission, keyset paging and a request deadline bound the interface. Substring search remains linear. Repeat with real distributions and concurrent users before choosing an additional text index. These measurements omit the full API request and browser rendering.


## Finite selection benchmark

[Version 3 at seed 42](benchmarks/selection.json) measured address selection separately from unrestricted editing. Priority found the first mismatch in 811 ms and finished confirmation and reduction in 2,078 ms. Both autonomous strategies visited all 43 prefixes and 16 terminal schedules on each clean address build. The fixed script tests a single reference path. See the [method and scope](benchmarks/arena.md) before comparing strategies.

## Service-owned comparison cleanup

On 2026-12-22, `make profile` on PostgreSQL 18.7 added 10,000 historical GitHub comparison links to the 200,000 settled runs and one million events. Under the scheduler role the empty cancellation query touched one shared buffer and took 0.069 ms. Lookup by run ID took 0.065 ms. The empty recovery scan took 0.032 ms. These are individual post-vacuum server timings. A queue with unfinished work or lock contention needs separate measurements. The literal history search with no match took 43.730 ms, versus 0.388 ms for the deep cursor page.
