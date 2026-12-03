# Kagami

Mirakurun + EPGStation の上で動く視聴・録画予約フロントエンドです。
Mirakurun と EPGStation は含みません。既存の環境に URL で接続します。

## ディレクトリ構成

```
compose.yml        全サービスを include するエントリーポイント
.env.example       接続先などの環境設定
proxy/             Caddy。web・EPGStation API・transcoder を同一オリジンにまとめる
apps/web/          フロント（Vite + React）
apps/transcoder/   トランスコードサーバー（Go）。ライブと録画を HLS（fMP4）に変換する
```

## ルーティング

| パス           | 転送先              |
| -------------- | ------------------- |
| `/api/epg/*`   | EPGStation `/api/*` |
| `/socket.io/*` | EPGStation          |
| `/api/play/*`  | transcoder          |
| `/*`           | web                 |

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
cp .env.example .env   # EPGSTATION_URL と PLAY_DEV_URL を開発マシンから届く URL にする
pnpm dev
```

`pnpm dev` は `apps/web` の Vite を起動します。`/api/epg/*`・`/socket.io/*` は EPGStation へ、`/api/play/*` は `PLAY_DEV_URL`（既定はローカルの transcoder）へ転送されます。

### EPGStation の API 型

`apps/web/src/api/epgstation/openapi.json` は EPGStation の `/api/docs` を保存したものです。EPGStation を更新したら取り直して型を再生成します。

```sh
curl -o apps/web/src/api/epgstation/openapi.json "$EPGSTATION_URL/api/docs"
pnpm --filter @kagami/web gen:epg
```

### transcoder

`apps/transcoder` は Go のモジュールです。チェックはルートの `pnpm check` から `go vet` と `go test` も流れます。

```sh
go -C apps/transcoder test ./...
go -C apps/transcoder run .   # MIRAKURUN_URL / EPGSTATION_URL / TRANSCODER_HWACCEL=software などを環境変数で渡す
```

- ライブは Mirakurun から priority 0 で受信し、[tsreadex](https://github.com/xtne6f/tsreadex) で PID と音声の構成を固定し、ARIB 字幕を ID3 timed metadata に変換してから ffmpeg に渡します。字幕を載せるため、HLS は TS セグメントです。
- EPGStation の録画（既定 2）が優先され、録画が始まると視聴は止まります。
- 同じ放送局・画質のライブは 1 本の変換を共有し、最後の視聴者がいなくなるとすぐにチューナーを返します。
- 録画も EPGStation の `/api/videos/{id}` から tsreadex を通して変換します。指定位置へは平均ビットレートから求めたバイト位置に Range で飛び、読んだ先の PCR で時刻を確かめて補正します（誤差はおおむね 1 秒以内）。
