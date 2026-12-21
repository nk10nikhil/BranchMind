# Trusted local fixtures only. No hosted target or registry push.
FROM golang:1.27.5-bookworm@sha256:d545147393d9f53226bb60624f0f53a6173493c9d3eb456ec800e15b9152036e AS control-build
WORKDIR /src
ENV CGO_ENABLED=0 GOTOOLCHAIN=local
COPY services/control/go.mod services/control/go.sum ./
RUN go mod download && go mod verify
COPY services/control/cmd ./cmd
COPY services/control/internal ./internal
RUN --network=none go build -mod=readonly -buildvcs=false -trimpath -o /out/ ./cmd/...

FROM node:26.15.1-bookworm-slim@sha256:91800df00693b328158b9ed5ed77eb28d63afdba500fed37789eed57dc17e214 AS node-base
WORKDIR /app
ENV NEXT_TELEMETRY_DISABLED=1
COPY --chmod=0555 infra/images/local /usr/local/bin/branchmind-local

FROM node-base AS engine
COPY package*.json .node-version ./
RUN test "$(node -v)" = "v$(cat .node-version)" && npm ci --omit=dev --ignore-scripts --no-audit --no-fund
COPY config.schema.json tsconfig.json ./
COPY apps/cli ./apps/cli
COPY packages ./packages
COPY fixtures ./fixtures
COPY scripts/smoke.ts ./scripts/
RUN --network=none node apps/cli/worker.ts --revisions

FROM node-base AS web-build
WORKDIR /app/apps/web
COPY apps/web/package*.json ./
RUN npm ci --ignore-scripts --no-audit --no-fund
COPY apps/web/ ./
WORKDIR /app
COPY --from=engine /app/ ./
COPY scripts/web-assets.ts ./scripts/
RUN --network=none node scripts/web-assets.ts && npm --prefix apps/web run build && rm -rf apps/web/.next/cache

FROM node-base AS web-deps
COPY apps/web/package*.json ./
RUN npm ci --omit=dev --ignore-scripts --no-audit --no-fund

FROM node-base AS web
ENV NODE_ENV=production HOME=/tmp
COPY --from=web-deps /app/node_modules ./node_modules
COPY --from=web-build /app/apps/web/package.json /app/apps/web/next.config.mjs ./
COPY --from=web-build /app/apps/web/public ./public
COPY --from=web-build /app/apps/web/.next ./.next
USER 65532:65532
ENTRYPOINT ["/usr/local/bin/branchmind-local", "web"]

FROM node-base AS migrate
COPY --from=control-build /out/migrate /usr/local/bin/migrate
COPY db/migrations ./db/migrations
WORKDIR /app/services/control
USER 65532:65532
ENTRYPOINT ["/usr/local/bin/branchmind-local", "migrate"]

FROM node-base AS api
COPY --from=engine /app/ ./
COPY --from=control-build /out/api /usr/local/bin/api
USER 65532:65532
ENTRYPOINT ["/usr/local/bin/branchmind-local", "api"]

# Use the lockfile's exact Playwright release and the same Node binary as
# other targets. Browser images have no access to database mounts in CI.
FROM mcr.microsoft.com/playwright:v1.66.1-noble@sha256:6e51ecafc37cbc4a35e851b5610767561f89e7f0de7d2e91032b74a24f854199 AS browser
WORKDIR /app
COPY --from=node-base /usr/local/bin/node /usr/local/bin/branchmind-local /usr/local/bin/
COPY --from=engine /app/ ./
ENV HOME=/tmp PLAYWRIGHT_BROWSERS_PATH=/ms-playwright
RUN --network=none test "$(node -v)" = "v$(cat .node-version)" && node -e "require('node:fs').accessSync(require('playwright').chromium.executablePath(), 1)"

FROM browser AS worker
USER 65532:65532
ENTRYPOINT ["/usr/local/bin/branchmind-local", "worker"]

FROM browser AS cli
WORKDIR /tmp
USER 65532:65532
ENTRYPOINT ["/usr/local/bin/branchmind-local", "cli"]

# The local scheduler uses the bundled synthetic worker subprocess. Output
# and database mounts must never be provided to a hosted browser attempt.
FROM browser AS coordinator
COPY --from=control-build /out/coordinator /usr/local/bin/coordinator
USER 65532:65532
ENTRYPOINT ["/usr/local/bin/branchmind-local", "coordinator"]
