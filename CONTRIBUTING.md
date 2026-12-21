# Contributing
Use a feature branch, pin dependencies and add a regression case with each fix. Run make verify before review. Include sanitized proof, limitations, security impact and rollback notes. Never add customer data. Publication and license selection await the owner.

## Before submitting

- Read AGENTS.md and the [current checkpoint](docs/SESSION_HANDOFF.md). Keep the master specification intact.
- Use `make bootstrap web-install` and `make verify web-check web-build`. Add `make test-control restore upgrade` for Go or SQL changes, and `make journey` for dashboard changes. Check advisories with `make audit`.
- Treat applied migrations as immutable. Regenerate the client after OpenAPI changes using `cd apps/web && node_modules/.bin/openapi-typescript ../../services/control/api/openapi.json -o app/generated.d.ts`. Check route registration and tenant denial.
- Review the staged changes with `git diff --cached` and `scripts/check-index.sh`. Record reproducible commands, failed attempts and unresolved gates. Run the [release rehearsal](docs/operations/release-check.md) on committed code.
- Use synthetic examples. Exclude reports, local data, credentials and provider state. Never publish images, activate deployments or modify production from verification jobs.
