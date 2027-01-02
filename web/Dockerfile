# syntax=docker/dockerfile:1

FROM node:24-alpine AS builder
WORKDIR /repo

ARG NPM_REGISTRY=https://registry.npmmirror.com
ENV COREPACK_NPM_REGISTRY=${NPM_REGISTRY} \
    COREPACK_ENABLE_DOWNLOAD_PROMPT=0

RUN corepack enable && corepack prepare pnpm@10 --activate

COPY packages/ui/package.json ./packages/ui/package.json
COPY web/package.json web/pnpm-lock.yaml ./web/
RUN --mount=type=cache,id=vera-pnpm-store,target=/pnpm/store \
    pnpm --dir web install --frozen-lockfile --store-dir=/pnpm/store --registry=${NPM_REGISTRY} --config.strict-dep-builds=false

COPY packages/ui ./packages/ui
COPY web ./web
RUN pnpm --dir web build:visitor && pnpm --dir web build:desk

FROM caddy:2-alpine AS runtime
COPY web/Caddyfile /etc/caddy/Caddyfile
COPY --from=builder /repo/web/dist-visitor /srv/visitor
COPY --from=builder /repo/web/dist-desk /srv/desk

EXPOSE 5173 5174
