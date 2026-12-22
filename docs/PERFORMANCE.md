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

## Noisy tenant and bounded overload

On 2026-12-22, three fresh `make capacity` trials used PostgreSQL 18.7, Go 1.27.5 with race instrumentation and the local HTTP handlers. The [raw microsecond samples](benchmarks/handler-queue.json) include the initial burst after login and synthetic project setup. Each trial submitted 60 simultaneous requests from six sessions sharing one actor, with an eight-connection API pool. Forty admissions succeeded and 20 returned 429 with Retry-After. No 5xx responses occurred. The pool recorded 132 empty acquisitions per trial, including setup.

| Trial | Admission p95 ms | Throttle p95 ms | Summary p95 ms | Quiet tenant admission through claim ms |
|---|---:|---:|---:|---:|
| 1 | 122.309 | 128.151 | 17.905 | 8.165 |
| 2 | 124.892 | 130.502 | 25.425 | 7.250 |
| 3 | 128.507 | 135.115 | 23.021 | 8.408 |

The noisy tenant filled both worker slots across three projects, leaving its other jobs queued. The quiet tenant obtained the next claim. Each trial settled 41 synthetic jobs exactly once and read 80 summaries concurrently. Total measured handler and queue time was 344–367 ms per trial. This isolates local handler, database and scheduler work. It excludes browser execution, external network, TLS and service startup. Browser soak and type checking shared this workstation during the measurements. No production latency or fairness commitment follows from this short test.

## Two-minute scripted browser soak

On the same host, `make soak` started Chromium 161.0.8219.4 in 52 ms and ran two concurrent fixture pairs continuously for 120,274 ms. All 1,498 inversions produced the expected IDs, both submissions returned HTTP 200 and every batch ended with zero browser contexts. [Raw samples](benchmarks/soak.json) give p50 151 ms, p95 170 ms and p99 184 ms. Node consumed 67,168 ms CPU and reached 306,524 KiB peak RSS. The event loop p95 delay was 10.75 ms. Available memory stayed above 5,961 MiB. Serialized semantic traces totaled 9,515,296 bytes. RSS samples every 25 batches rose from 174,708 to 283,156 KiB with intervening declines. This short run does not establish steady-state memory use. Measure browser subprocesses and run a longer observation before sizing a fleet.

## Live execution query

On 2026-12-22, `make profile` loaded 10,000 eight-node progress snapshots alongside 200,000 runs. Under the restricted API role the exact progress query took 0.329 ms in a single EXPLAIN ANALYZE. PostgreSQL used indexes for the run, job, attempt, snapshot, expiry and event lookups. Only the small membership table had sequential scans. The profile verifies the returned graph and rejects sequential scans on the five large run and progress tables. This measures a local database statement with a small projection, excluding HTTP, larger graphs and production contention.

## Owner inventory at 100,000 runs per project

On 2026-12-22 PostgreSQL 18.7 executed the read-only inventory under the API role. The original aggregate took 300.277 ms and looked up 100,000 completed jobs by primary key. Moving the open-work predicates to the joins allowed one scan of the open deadline index, reducing the local statement time to 81.014 ms. Those first two trials had no usage reservations.

Adding 200,000 settled reservations to the benchmark exposed a similar pattern in the reservation join. That statement took 257.343 ms. With migration 024 the same populated fixture took 79.201 ms using a single index-only scan of unsettled reservations. The result contained 100,000 runs, 5,000 unmanaged reports, zero open jobs and zero reserved units for the selected project. The exact progress query took 0.338 ms. Run `make profile` to reproduce the populated case. Each duration is a single local EXPLAIN ANALYZE, excluding API middleware, under workstation load. The aggregate still scales with project history. Plan a maintenance window for the transactional index build on any populated database.

A later run extended `make profile` to both preview scopes. Organization inventory took 94.299 ms for the tenant with five members, one project, 100,000 runs and 5,000 unmanaged reports. Project inventory took 70.938 ms. Both plans used the two partial indexes and the benchmark checked counts under row-level security. A clean release rehearsal shared this host. Larger organization sizes and multiple active projects need separate measurements.

## Owner previews including repository settings

On 2026-12-22 with 16ed837, PostgreSQL 18.7 and the same synthetic dataset, `make profile` measured 84.111 ms for the organization and 83.889 ms for its project. Each included 100,000 runs, 5,000 unmanaged reports and one enabled binding. The new aggregate executed once per statement, taking 1.287 ms and 0.415 ms respectively. These single EXPLAIN ANALYZE samples include database role checks. They exclude HTTP, network latency and provider calls.

## Linux process memory during the two-pair soak

With b888220 on 2026-12-22, `make soak` completed 1,314 scripted inversions in 121,320 ms with zero observed errors. Latency was 169 ms at p50, 216 ms at p95 and 266 ms at p99. A clean build and browser tests shared this workstation. The [raw run](benchmarks/soak-tree.json) records 27 samples after closing contexts, starting at the first batch and repeating every 25 batches.

Each sample included seven processes. Total sampled resident memory went from 517,744 KiB to 668,952 KiB and anonymous resident memory went from 173,980 KiB to 323,232 KiB. Node alone reported a 306,296 KiB peak. Six short-lived children exited during collection and were excluded from those samples. Summed RSS can double-count shared pages. Between-batch readings miss active renderers and do not establish an upper bound. Investigate whether retained memory levels off over a longer run before proposing fleet limits.

The earlier 78-comparison load sample remains historical. On 9d55a75 the host reported 4,859 MiB at the 20-pair check, below the 5,824 MiB guard. One and five pairs completed 3 and 15 comparisons respectively with no errors. The release rehearsal stopped at that gate.
