# DNS-01 で証明書を取るために、Cloudflare の DNS のプラグインを入れた Caddy を作る
FROM caddy:2.10.2-builder-alpine AS build
RUN xcaddy build --with github.com/caddy-dns/cloudflare@v0.2.4

# Caddyfile をイメージに含め、docker compose up --build で変更が反映されるようにする
FROM caddy:2.10.2-alpine
COPY --from=build /usr/bin/caddy /usr/bin/caddy
COPY Caddyfile Caddyfile.https routes.caddy /etc/caddy/
# KAGAMI_DOMAIN があれば HTTPS（Caddyfile.https）、なければ HTTP（Caddyfile）で動かす
CMD ["sh", "-c", "exec caddy run --adapter caddyfile --config /etc/caddy/Caddyfile${KAGAMI_DOMAIN:+.https}"]
