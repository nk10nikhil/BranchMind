# Engineering decisions
## 001 • Local first
Use Node native type stripping, strict TypeScript with no emit, exact npm dependencies and a single lock. This avoids a transpiler in the local replay path. Keep ESM .ts imports and test native execution on pinned Node. Revert to a build step if supported runtime targets change.
## 002 • Browser boundary
Use sandboxed Chromium and fresh contexts against owned, stateless, loopback fixtures. Do not equate local contexts with isolated infrastructure. Refuse arbitrary previews until a separate execution network, disposable machines and broker are independently verified. Stop local runs on reset or launch failure.
