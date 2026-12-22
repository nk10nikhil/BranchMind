# Roadmap

Use [the tracker](BUILD_STATUS.md) as the record of verified milestones. Keep work on synthetic data until the [isolation boundary](isolation/README.md) has independent evidence.

1. Close the next local workflow gaps. Keep all run receipts tied to exact supported builds. Add retention holds and a restricted provider-dependency count to the local inventories. Require fresh authorization and explicit confirmation before enqueueing any cleanup.
2. Extend the synthetic Check lifecycle to handle abandoned, still-running Checks under explicit policy. Keep the live consumer disabled.
3. Expand the action and schedule corpus, collect historical examples only with appropriate ownership, and publish per-seed outcomes. Extend the local queue fairness and two-minute replay trials with sustained load, process tree memory and residual flakiness measurements. Verify accessibility manually.
4. Prove VM teardown, independent network denial, broker authentication, artifact policy and offboarding before any hosted execution. Complete signed immutable image release, alarms and rollback integration.
5. With separate approvals, verify an isolated GitHub App sandbox and costed staging target. Promote only after all [release gates](operations/runbooks.md), including recovery, are evidenced.
