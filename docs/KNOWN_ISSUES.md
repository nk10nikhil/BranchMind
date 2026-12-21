# Known issues
- Only owned local fixtures may run. Real VM isolation, egress enforcement and remote worker credentials remain release blockers.
- No authorized cloud environment, public identity provider or GitHub App sandbox. Adapters use test doubles. Production endpoints are disabled. Docker is unavailable on this workstation. CI exercises packaging and local readiness, without a containerized browser run.
- Three autonomous address controls hit the 12-state benchmark cap. Treat them as inconclusive. See [Arena](benchmarks/arena.md) and [measurements](PERFORMANCE.md).
- Reports expire logically. New worker JSON has opt-in local expiration. Durable object deletion, backup expiry, offboarding and recovery at production scale still need verification. Do not use customer data.
- [Tracker](BUILD_STATUS.md) lists additional missing functionality. [Test history](TEST_REPORT.md) preserves failures and their follow-up checks.
