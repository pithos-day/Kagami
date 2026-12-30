# Kagami

Mirakurun + EPGStation の上で動く視聴・録画予約フロントエンドです。
Mirakurun と EPGStation は含みません。既存の環境に URL で接続します。

## ディレクトリ構成

```
compose.yml        全サービスを include するエントリーポイント
.env.example       接続先などの環境設定
proxy/             Caddy。web と server を同一オリジンにまとめる
apps/web/          フロント（Vite + React）
apps/server/       ログインとアカウントの管理（Go）。権限を確かめて EPGStation と transcoder に転送する
apps/transcoder/   トランスコードサーバー（Go）。ライブと録画を HLS に変換する
data/              server のユーザー情報（リポジトリには含めない）
```

## ルーティング

| パス                          | 転送先                                            |
| ----------------------------- | ------------------------------------------------- |
| `/api/auth/*`・`/api/users/*` | server（ログインとユーザー管理）                  |
| `/api/epg/*`                  | server → EPGStation `/api/*`（許可した API だけ） |
| `/api/play/*`                 | server → transcoder                               |
| `/api/kagami/*`               | server（予約した人・チューナーの使用状況）        |
| `/socket.io/*`                | server → EPGStation                               |
| `/manifest.webmanifest`       | server（アプリ名とアイコン）                      |
| `/*`                          | web                                               |

## アカウント

最初に開くと管理者の作成画面になります。ほかの人のアカウントは管理者が「ユーザー」画面で追加します。

- 一般ユーザー: 番組表・検索・予約・視聴・録画の再生ができます。取り消せるのは自分で入れた予約だけです。誰が予約したか、誰がチューナーで視聴中かが表示されます。
- 管理者: 加えて、ほかの人の予約の取り消し、ルールの予約の除外と重複の解除、録画の削除（7 日間はゴミ箱に残り、元に戻せます）、ルール、ユーザーの管理ができます。

この制限は Kagami を通したときだけ効きます。EPGStation（8888）と Mirakurun（40772）のポートに直接つなげば制限なく操作できます。

パスワードを忘れたときは、サーバーで次のように再設定します（動いている server を止めてから実行します）。

```sh
docker compose stop server
echo '新しいパスワード' | docker compose run --rm -T server reset-password <ユーザー名>
docker compose start server
```

## セットアップ

```sh
git clone https://github.com/pithos-day/Kagami.git /data/kagami
cd /data/kagami
cp .env.example .env   # 接続先を環境に合わせて編集
docker compose up -d --build
```

ブラウザで `http://<サーバー>:20003` を開きます（ポートは `.env` の `KAGAMI_PORT` で変えられます）。ホストに公開するのは proxy だけで、web・server・transcoder は compose のネットワークの中でだけ受けます。

HTTPS で開けるようにするには、ドメインの A レコードをサーバーの LAN の IP に向け、`.env` に `KAGAMI_DOMAIN` などを書きます（`.env.example` の「HTTPS で公開する」）。サーバーをインターネットに公開する必要はありません。証明書は次のどちらかで用意します。

- Cloudflare の DNS を使い、Let's Encrypt の DNS-01 で自動で取る（`compose.https.yml`）
- 自分で用意した証明書を置く（`compose.https-cert.yml`）

HTTPS にすると、ホーム画面に追加してアプリのように開くことと、通知（設定の「通知」）が使えます。通知は、録画の失敗・予約の競合・容量の上限を、アプリを閉じていても知らせます。iPhone・iPad では、ホーム画面に追加したアイコンから開いてオンにします。通知はブラウザの提供元（Google・Apple・Mozilla など）の push サービスを通りますが、中身は暗号化されていて読まれません。

BS/CS の表示（放送波の切り替えと、チャンネルを隠す設定）は、開発環境にアンテナがないため、実際の放送では確かめていません。

更新するときも同じく `git pull && docker compose up -d --build` で、web と proxy（Caddyfile）の変更が反映されます。

## 開発

```sh
pnpm install
cp .env.example .env   # KAGAMI_DEV_URL をデプロイ済みの Kagami の URL にする
pnpm dev
```

`pnpm dev` は `apps/web` の Vite を起動します。`/api/*`・`/socket.io/*` は `KAGAMI_DEV_URL`（デプロイ済みの Kagami）へ転送するので、そこでログインしたアカウントで動きます。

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
- 放送中の番組のサムネイルは、空いているチューナーで本チャンネルを 1 分おきに順に受信して 1 枚ずつ作ります（変換のセッションは作りません）。取っている間も 1 本は空けておき、足りなければ取りません（もう受信している局は、チューナーを増やさないので取ります）。視聴が始まるときは受信をやめて譲ります。取るついでに受信状況（受信したチューナー、C/N、パケットの欠け）も測り、続けて悪い局には一覧で印を出します。局とチューナーの組ごとの値は、設定の「アンテナ」で見られます（C/N は tuner-signal を動かしているときだけ）。集めるかどうかは設定の「放送中の番組」で決めます（既定の「自動」はチューナーが 2 本以上のときだけ。「集める」は最後の 1 本も使います）。
- 録画も EPGStation の `/api/videos/{id}` から tsreadex を通して変換します。指定位置へは平均ビットレートから求めたバイト位置に Range で飛び、読んだ先の PCR で時刻を確かめて補正します（誤差はおおむね 1 秒以内）。
