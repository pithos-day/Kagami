# ビルドコンテキストはリポジトリルート（pnpm workspace の lockfile を使うため）
FROM node:24-alpine AS build
RUN npm install -g pnpm@11.8.0
WORKDIR /repo

COPY package.json pnpm-lock.yaml pnpm-workspace.yaml ./
COPY apps/web/package.json apps/web/
RUN pnpm install --frozen-lockfile --filter @kagami/web

COPY apps/web apps/web
RUN pnpm --filter @kagami/web build

FROM caddy:2.10.2-alpine
COPY apps/web/Caddyfile /etc/caddy/Caddyfile
COPY --from=build /repo/apps/web/dist /srv
