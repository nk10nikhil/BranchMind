# Execution progress

Open a selected run with evidence permission and expand **Show execution graph**. Follow a child with the Down key or its parent with Up. Use **Search states** to filter by ID or action. Every node represents a pair of semantic states. A differing node is an observation. The run verdict records whether a regression was confirmed.

The coordinator requests newline-delimited snapshots from the local synthetic worker. Other worker invocations retain a single receipt. Each snapshot contains only transition and pruning totals, parent indices, action kinds and difference flags. It has at most 250 nodes. No browser strings, values, response identifiers or credentials enter this channel. A strict parser checks the 16 KiB line budget, 1,204 snapshot ceiling, increasing transition count and unchanged previous nodes. Incomplete or malformed output prevents settlement as a successful comparison.

A heartbeat writes at most one new snapshot per second. The current attempt and fence must still own the lease. The terminal snapshot commits with the result after its counts agree with the stored report. Transition totals include confirmation and minimization. The graph records discovery or the pinned replay path. A retry starts without its predecessor's graph.

`GET /v1/runs/{id}/progress` requires the organization header and an authorized session. The response gives the run status, attempt number, elapsed and remaining milliseconds, active worker count and an optional snapshot. Timing uses the database clock and includes queue time. Elapsed time freezes at the final transition. Remaining time is zero on terminal jobs. A live lease counts as one worker. The server does not estimate a completion percentage. Viewer access is denied and a different organization's run returns 404.

Migration 023 keeps only the latest snapshot per run. The database hides snapshots after seven days or earlier report expiration. With local expiry enabled, the coordinator removes up to 32 expired projections each minute. Run metadata, exported files and backups have separate lifecycles. See [retention](retention.md).
