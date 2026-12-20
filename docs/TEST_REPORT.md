# Test report

2026-12-21 • Initial inventory. No prior tests or repository history.

- 50a6e8b • BM_EDGE=1 make verify passed. Pinned Chromium subsequently passed make smoke. Independent review caught absent paths in CI lint and suggested inspecting Linux renderer sandbox status.
- M01 development • First control run failed because the snapshot used the accessible name of the output instead of its visible text. Fixed extraction and retained the label assertion. Rerun passed all eight comparisons in 1233 ms with Chromium 161.0.8219.4.
- 18217ef • make verify passed locally (1272 ms matrix). [CI failed](https://github.com/nk10nikhil/BranchMind/actions/runs/50665352688) at smoke on Ubuntu 24.04 with Chromium reporting no usable sandbox. Select supported Ubuntu 22.04 in CI and retain sandbox assertions.
- c8c519b • [Ubuntu 22.04 CI](https://github.com/nk10nikhil/BranchMind/actions/runs/50665523724) passed make bootstrap verify in 26 s. No system security switches changed.
- M02 development • Fast-check import failed initially. Switched to its ESM namespace. Reviewer reproduced cancellation after final leaf returning exhausted. Linked deadlines and post-execution checks now tested. One context remained after a failed pair due to racing close calls. Awaited the same close promise and passed three fresh reruns plus make verify. Synthetic body now byte-bounded and pinned per side, status observed from actual fixture response.
- e29e84f • [CI passed](https://github.com/nk10nikhil/BranchMind/actions/runs/50665726652), including search, cancellation and context disposal.
- M03 development • node tests/e2e/proof.ts found the violation in 891 ms. Three confirmations and seven reduction probes, 75 transitions, 2241 ms before export. Clean exported suite took 2375 ms including frozen offline install. Base passed 165 ms, broken failed only its selected ID assertion 154 ms, fixed passed 178 ms.
- 41244fa • [CI passed](https://github.com/nk10nikhil/BranchMind/actions/runs/50665920973) including offline export verification.
- M04 development • 360 px overflow from implicit grid sizing and a positioned screen-reader label. Axe also caught two accessible-name mismatches. Fixed containment, responsive timeline wrapping, text labels and transient theme contrast. make verify passed all 8 theme/viewport combinations, keyboard stepping, dialog, command palette, ZIP download and CLI round trip. Manual screen reader and zoom review remain open.
- a48d834 • [CI passed](https://github.com/nk10nikhil/BranchMind/actions/runs/50666688419) after CLI and responsive checks.
- 5fdc869 • [CI passed](https://github.com/nk10nikhil/BranchMind/actions/runs/50666862815) after synthetic isolation contracts. make test-infra verified six mocked Terraform plans locally.
- Local control integration • scripts/control-test.sh passed PostgreSQL migrations, role matrix, race and recovery checks. scripts/control-smoke.sh returned a completed blocking run with six phase events and correct semantic IDs.
