# Security
Use owned disposable data only. Report issues privately to the repository owner through a verified channel. Withhold live credentials and raw traces. No public security contact has been designated yet. See the [threat model](docs/security/threat-model.md).

Do not expose local accounts, synthetic fixtures, browser workers or the coordinator socket to the internet. Limit any reproduction to owned synthetic data. Include a commit ID, affected component, environment, expected permissions and a sanitized reproduction. Keep exploit material, secrets and customer evidence out of public issues.

The maintainer should acknowledge through the private reporting channel, isolate affected releases, restrict new access, preserve minimal evidence and coordinate a patch and advisory. Re-run the appropriate tests and rotate affected credentials before reopening access. See the [incident runbooks](docs/operations/runbooks.md). There is currently no production release or guaranteed response window.
