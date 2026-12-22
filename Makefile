export PATH := $(CURDIR)/.tools/node/bin:$(CURDIR)/.tools/terraform/bin:$(CURDIR)/.tools/go/bin:$(CURDIR)/.tools/pg/usr/lib/postgresql/18/bin:$(CURDIR)/node_modules/.bin:$(PATH)
export LD_LIBRARY_PATH := $(CURDIR)/.tools/pg/usr/lib/x86_64-linux-gnu$(if $(LD_LIBRARY_PATH),:$(LD_LIBRARY_PATH))
.PHONY: bootstrap smoke fmt-check lint typecheck verify
bootstrap:
	@test "$$(node -v)" = "v$$(cat .node-version)" || (echo 'Install Node listed in .node-version'; exit 2)
	npm ci --ignore-scripts
	playwright install chromium --only-shell
smoke:
	node scripts/smoke.ts
fmt-check:
	prettier --check '**/*.{ts,tsx,css,html}' tsconfig.json package.json
lint:
	biome lint $(wildcard scripts apps/cli packages fixtures tests workers apps/web/app/*.tsx apps/web/app/client.ts apps/web/app/report.ts apps/web/proxy.ts)
typecheck:
	tsc -p tsconfig.json
verify: fmt-check lint typecheck smoke
.PHONY: test-integration
test-integration:
	node apps/cli/main.ts controls
verify: test-integration
.PHONY: test test-discovery
test:
	node --test tests/unit/*.ts
test-discovery:
	node --test tests/integration/*.ts
verify: test test-discovery
.PHONY: test-e2e
test-e2e:
	node tests/e2e/export.ts
	node tests/e2e/proof.ts
	node tests/e2e/report.ts
	node --test tests/e2e/cli.ts
verify: test-e2e
.PHONY: demo doctor dev benchmark test-security
demo:
	@node apps/cli/main.ts demo
doctor:
	@node apps/cli/main.ts doctor
dev:
	node apps/cli/main.ts fixtures
benchmark:
	node apps/cli/main.ts benchmark
test-security:
	tests/security/clean.sh
	node --test tests/integration/isolation.ts workers/browser/isolation.test.ts workers/browser/launcher.test.ts
.PHONY: test-infra
verify: test-security
test-infra:
	CHECKPOINT_DISABLE=1 infra/terraform/check.sh
.PHONY: test-control control control-smoke
control:
	scripts/control-dev.sh
control-smoke:
	scripts/control-smoke.sh
test-control:
	test -z "$$(gofmt -l services/control)"
	scripts/control-test.sh
.PHONY: profile restore
profile:
	scripts/profile.sh
restore:
	scripts/restore.sh
.PHONY: web-install web-build web web-check
export NEXT_TELEMETRY_DISABLED := 1
web-install:
	npm --prefix apps/web ci --ignore-scripts
web-build:
	node scripts/web-assets.ts
	npm --prefix apps/web run build
web:
	npm --prefix apps/web start
web-check:
	cd apps/web && node_modules/.bin/openapi-typescript ../../services/control/api/openapi.json -o app/generated.d.ts --check
	cd apps/web && node_modules/.bin/tsc --noEmit
.PHONY: test-web
test-web:
	node tests/e2e/web.ts
.PHONY: test-arena
test-arena:
	node --test tests/benchmarks/*.test.ts
verify: test-arena
.PHONY: load-test
load-test:
	@node tests/load/pairs.ts
.PHONY: test-provenance
test-provenance:
	node --test tests/security/provenance.test.ts
.PHONY: upgrade
upgrade:
	scripts/upgrade.sh
.PHONY: journey
journey:
	scripts/control-cluster.sh scripts/journey.sh
	scripts/control-cluster.sh scripts/journey.sh boreal
	scripts/control-cluster.sh scripts/journey.sh access
.PHONY: release-check clean
release-check:
	scripts/release-check.sh
clean:
	scripts/clean.sh
.PHONY: audit
audit:
	npm audit --audit-level=high
	npm --prefix apps/web audit --audit-level=high
	cd services/control && go mod verify && go run golang.org/x/vuln/cmd/govulncheck@v1.11.0 ./...
.PHONY: recovery
recovery:
	scripts/control-cluster.sh scripts/recovery.sh
.PHONY: github-journey
github-journey:
	scripts/github-journey.sh

.PHONY: capacity soak
capacity:
	scripts/control-cluster.sh env BM_CONTROL_TEST=disposable bash -ec 'cd services/control && go test -race -count=1 -v -tags capacity -run "^TestAdmissionCapacity$$" ./internal/api'
soak:
	@node tests/load/pairs.ts --soak
