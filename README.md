# Kagami

Mirakurun + EPGStation の上で動く視聴・録画予約フロントエンドです。
Mirakurun と EPGStation は含みません。既存の環境に URL で接続します。

## ディレクトリ構成

```
compose.yml        全サービスを include するエントリーポイント
.env.example       接続先などの環境設定
proxy/             Caddy。web・EPGStation API・transcoder を同一オリジンにまとめる
apps/web/          フロント（Vite + React）
apps/transcoder/   トランスコードサーバー（未実装）
```

## ルーティング

| パス             | 転送先               |
| ---------------- | -------------------- |
| `/api/epg/*`     | EPGStation `/api/*`  |
| `/streamfiles/*` | EPGStation（HLS）    |
| `/socket.io/*`   | EPGStation           |
| `/api/play/*`    | transcoder（未実装） |
| `/*`             | web                  |

## セットアップ

```sh
git clone https://github.com/pithos-day/Kagami.git /data/kagami
cd /data/kagami
cp .env.example .env   # 接続先を環境に合わせて編集
docker compose up -d --build
```

更新するときも同じく `git pull && docker compose up -d --build` で、web と proxy（Caddyfile）の変更が反映されます。

## 開発

```sh
pnpm install
cp .env.example .env   # EPGSTATION_URL を開発マシンから届く URL にする
pnpm dev
```

`pnpm dev` は `apps/web` の Vite を起動します。`/api/epg/*`・`/streamfiles/*`・`/socket.io/*` は、本番の proxy と同じように EPGStation へ転送されます。

### EPGStation の API 型

`apps/web/src/api/epgstation/openapi.json` は EPGStation の `/api/docs` を保存したものです。EPGStation を更新したら取り直して型を再生成します。

```sh
curl -o apps/web/src/api/epgstation/openapi.json "$EPGSTATION_URL/api/docs"
pnpm --filter @kagami/web gen:epg
```
