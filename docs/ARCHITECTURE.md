# System boundaries
```mermaid
flowchart LR
  CLI --> Engine
  Engine --> Chromium
  Chromium --> Fixtures
  CLI --> Evidence
  Evidence --> Report
```
The local path uses private filesystem evidence. All browser traffic must match the synthetic protocol. Hosted design separates a Go control plane, PostgreSQL, private artifact storage, a capability broker and disposable execution hosts. Hosted delivery depends on the security gate in section 07.
