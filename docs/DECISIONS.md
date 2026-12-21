# Engineering decisions
## 001 • Local first
Use Node native type stripping, strict TypeScript with no emit, exact npm dependencies and a single lock. This avoids a transpiler in the local replay path. Keep ESM .ts imports and test native execution on pinned Node. Revert to a build step if supported runtime targets change.
## 002 • Browser boundary
Use sandboxed Chromium and fresh contexts against owned, stateless, loopback fixtures. Do not equate local contexts with isolated infrastructure. Refuse arbitrary previews until a separate execution network, disposable machines and broker are independently verified. Stop local runs on reset or launch failure.

## 003 • Web integration
Use Next.js 16.5.3, React 19.3.1 and a separate frozen install. The OpenAPI generator 7.13.0 requires TypeScript 5.x, so the UI uses strict TypeScript 5.9.3 and the engine uses 7.1.2. This avoids forcing an incompatible peer dependency. make web-check rejects type drift. Reunify when the generator supports the pinned engine compiler. The build emits a static code template containing no customer data. Downloaded reports encode authorized JSON from the API and reuse the local replay template. Disable downloads if evidence cannot be authenticated.

## 004 • Database authority
Use PostgreSQL transactions for admission, leases, evidence references, reservations and outbox intent. Distinct runtime roles and tenant-scoped references guard ordinary queries. A non-login role owns the membership views. Preserve that identity on restore. Revisit a separate queue only after measuring contention. See [migration rehearsal](operations/upgrades.md).

## 005 • Evidence delivery
Keep the worker store JSON-only to avoid orphaned HTML and JUnit copies. The API checks the immutable publication digest before serving exact bytes. The web client verifies them against a separately authorized manifest and builds the offline replay locally. CLI bundles keep their own HTML and JUnit. A managed store with independently signed manifests and lifecycle receipts is still needed for hosting.

## 006 • Provider recovery
Bind a signed deployment pair to a single queued comparison. On redelivery reuse the original run. Record Check identity, conclusion and the details digest before updating the provider. Unknown or conflicting provider state blocks settlement. Do not infer a successful outcome from a completed status alone.
