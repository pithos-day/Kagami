# ビルドコンテキストはリポジトリルート（pnpm workspace の lockfile を使うため）

# データ放送のフォント（apps/fontgen）。元のフォントを google/fonts から取ってきて、太字と分割した woff2 を作る
FROM golang:1.27.5-alpine AS fonts
WORKDIR /src
COPY apps/fontgen/go.mod apps/fontgen/go.sum ./
RUN go mod download
COPY apps/fontgen ./
RUN go run . -out /fonts

FROM node:24-alpine AS build
RUN npm install -g pnpm@11.29.1
WORKDIR /repo

COPY package.json pnpm-lock.yaml pnpm-workspace.yaml ./
COPY apps/web/package.json apps/web/
RUN pnpm install --frozen-lockfile --filter @kagami/web

COPY apps/web apps/web
COPY --from=fonts /fonts apps/web/src/features/datacast/fonts
RUN pnpm --filter @kagami/web build

FROM caddy:2.10.2-alpine
COPY apps/web/Caddyfile /etc/caddy/Caddyfile
COPY --from=build /repo/apps/web/dist /srv
