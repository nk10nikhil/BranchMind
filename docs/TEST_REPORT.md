# Test report

2026-12-21 • Initial inventory. No prior tests or repository history.

- 50a6e8b • BM_EDGE=1 make verify passed. Pinned Chromium subsequently passed make smoke. Independent review caught absent paths in CI lint and suggested inspecting Linux renderer sandbox status.
- M01 development • First control run failed because the snapshot used the accessible name of the output instead of its visible text. Fixed extraction and retained the label assertion. Rerun passed all eight comparisons in 1233 ms with Chromium 161.0.8219.4.
