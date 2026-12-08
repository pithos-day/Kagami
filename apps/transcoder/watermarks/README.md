# 局のウォーターマークの型

CM を見分けるとき（試験的な機能）に使う、局のウォーターマーク（画面の右上の半透明のロゴ）の型です。
ファイル名は局の network_id（EPGStation のチャンネル ID を 100000 で割ったもの）で、transcoder のビルドのときに取り込みます。

ここに型のない局は、transcoder が録画から型を覚えます（違う番組の録画が 4 本そろったとき）。
ここに置いた型は、覚えた型より先に使います。

## 型を作る

同じ局の録画ファイル（EPGStation の videoFileId）を選んで、型を作ります。
番組ロゴやテロップが型に入らないよう、作りの違う番組（ニュースと映画・アニメなど）を 3 本以上選びます。

```sh
ssh <server> 'cd /data/kagami && docker compose exec -T transcoder kagami-transcoder watermark -name HBC 38 45 74' \
  > apps/transcoder/watermarks/32690.json
```

コミットしてデプロイ（transcoder をビルドし直す）すると使われます。
