# Abandoned fixture Checks

A fixture comparison may be stuck with an unfinished job after its execution deadline. The webhook delivery has a separate, longer deadline. A trusted test route can set `Route.CloseExpiredFixture` to close an existing Check in that interval. The option defaults to off and requires both local mode and a marked test transport. No webhook or project setting can enable it.

The [dispatcher](../../services/control/internal/github/dispatch.go) must hold an ordinary delivery claim. The current PR, both verified preview identities and digests, repository binding, service actor and original run must still match. PostgreSQL must confirm that the service-owned job is overdue and unfinished. Healthy work and manual comparisons continue to wait.

Two complete mock listings must identify the same unique in-progress Check for this App, head and delivery. A prior publication intent prevents this fallback. With those guards satisfied, the dispatcher records an immutable `action_required` intent, rechecks the lease and updates the mock Check with the public landing page only. In a later claim a matching completed Check can settle a lost response without another PATCH. After settlement, the normal orphan sweep cancels the unfinished job and releases the reservation once.

Run `make test-control` against its disposable cluster. The `TestDispatchWithDatabaseFence/abandoned` scenario advances the fixture job deadline in PostgreSQL, exercises the disabled policy, loses the PATCH response and checks the journal, Check count, cancellation and reservation. `TestExpiredFixturePublicationFences` covers provider changes, throttling, claim loss and read-only recovery.

The policy cannot reopen an expired delivery or bypass [owner recovery](../control/github.md#one-time-check-recovery). If no eligible claim runs before the delivery expires or the provider remains ambiguous, keep the dead delivery for investigation. A provider change between the last observation and the write remains possible. Live Check mutation and production policy are unverified and disabled.
