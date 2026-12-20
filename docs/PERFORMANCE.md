# Performance

No measured capacity at baseline. Compare against section 11 of the specification with explicit denominators.

## Address fixture on Ubuntu 26.04 x64
2026-12-21 • Chromium 161.0.8219.4, seed 42, one browser pair at a time. One local benchmark using make benchmark with a 12-state ceiling. Broken was confirmed in 2061 ms with 75 transitions. Base took 1374 ms, fixed 1301 ms and benign 1280 ms. All three reached the state ceiling and were inconclusive. Scripted controls completed independently. No false positive rate, historical recall, throughput or latency percentile can be inferred from this sample.
