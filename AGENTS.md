# BranchMind engineering
Read [execution contract](BranchMind-Codex-Master-Prompt.md), [tracker](docs/BUILD_STATUS.md) and [handoff](docs/SESSION_HANDOFF.md) first. Inspect Git status, remotes (redact credentials) and CI before resuming. Keep the contract byte-for-byte intact.
- apps/cli orchestrates packages against synthetic fixtures. Services own database access. Web and workers never receive database credentials.
- From root use make bootstrap, make smoke and make verify. Use make demo for the local proof. Tool pins live in .node-version and package-lock.json.
- Test only owned synthetic fixtures. Require the Chromium sandbox. Never accept arbitrary targets, persist credentials, run customer scripts on privileged systems or enable hosted execution before section 07 is verified.
- Commit reviewed, tested slices on feature branches. Record exact evidence, limitations and next task. Confirm destination before pushing. Protect deployments and keep cloud spend at zero until authorized.
