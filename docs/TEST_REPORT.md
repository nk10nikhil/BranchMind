# Test report

2026-12-21 • Initial inventory. No prior tests or repository history.

- 50a6e8b • BM_EDGE=1 make verify passed. Pinned Chromium subsequently passed make smoke. Independent review caught absent paths in CI lint and suggested inspecting Linux renderer sandbox status.
- M01 development • First control run failed because the snapshot used the accessible name of the output instead of its visible text. Fixed extraction and retained the label assertion. Rerun passed all eight comparisons in 1233 ms with Chromium 161.0.8219.4.
- 18217ef • make verify passed locally (1272 ms matrix). [CI failed](https://github.com/nk10nikhil/BranchMind/actions/runs/50665352688) at smoke on Ubuntu 24.04 with Chromium reporting no usable sandbox. Select supported Ubuntu 22.04 in CI and retain sandbox assertions.
- c8c519b • [Ubuntu 22.04 CI](https://github.com/nk10nikhil/BranchMind/actions/runs/50665523724) passed make bootstrap verify in 26 s. No system security switches changed.
- M02 development • Fast-check import failed initially. Switched to its ESM namespace. Reviewer reproduced cancellation after final leaf returning exhausted. Linked deadlines and post-execution checks now tested. One context remained after a failed pair due to racing close calls. Awaited the same close promise and passed three fresh reruns plus make verify. Synthetic body now byte-bounded and pinned per side, status observed from actual fixture response.
