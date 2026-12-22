# Known issues
- Only owned local fixtures may run. Real VM isolation, egress enforcement and remote worker credentials remain release blockers.
- No authorized cloud environment, public identity provider or GitHub App sandbox. Adapters use test doubles. Production endpoints are disabled. Docker is unavailable on this workstation. CI exercises packaging and local readiness, without a containerized browser run.
- General editing at the 12-state cap remains inconclusive on clean address builds. The finite selection benchmark covers only distinct edits, causal deliveries and one submission. See [Arena](benchmarks/arena.md) and [measurements](PERFORMANCE.md).
- Reports expire logically. New worker JSON has opt-in local expiration. Durable object deletion, backup expiry, populated project and organization offboarding, and recovery at production scale still need verification. Do not use customer data.
- [Tracker](BUILD_STATUS.md) lists additional missing functionality. [Test history](TEST_REPORT.md) preserves failures and their follow-up checks.
