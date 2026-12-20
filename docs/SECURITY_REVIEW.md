# Security review

Scope and unverified controls are in the [threat model](security/threat-model.md). Hosted release is blocked.

## Local checks
Chromium launched with its sandbox enabled. On Linux, smoke tests check that renderers have no effective capabilities, use seccomp and cannot gain privileges. Only the approved synthetic documents may run. Raw data remains out of generated evidence. Additional [isolation contracts](isolation/README.md) exercise bounded grants and destination policy. Hosted browser execution remains prohibited pending an independent network, hardened VM and external lifetime controls.
