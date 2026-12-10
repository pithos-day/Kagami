# Kagami の開発方針

## エラーはフロントエンドで先に判定する

手元のデータだけで結果が分かるエラーは、API に送らずにフロントエンドで判定して断る。
理由と直し方を画面に出し、押しても失敗するボタンは押せなくする。

- 例: 時間が重なってチューナーが足りない予約（EPGStation は 500 を返す）は、予約一覧・チャンネル・チューナー数から判定する（`apps/web/src/lib/reserveConflict.ts`）
- 判定に要るデータがまだ取れていないときは止めず、API に任せる
- フロントエンドの判定は使い勝手のためのもの。権限や入力の検証は server でも必ず行う（API は直接呼べる）
- 判定のロジックは画面から分けて `lib/` などに置き、テストを書く

## アカウントに保存する設定を足すとき

設定の既定値は `apps/web/src/lib/settingDefaults.ts` にまとめて書き、各画面には書かない（キーはブラウザの保存先と同じ）。`createStoredFlag` / `useStoredFlag` は既定をここから読む。

`createStoredFlag` / `createStoredStore` に `{ sync: true }` を付けた設定は、server が保存してよい項目にも足す（`apps/server/internal/store/preferences.go` の `preferenceValidators`）。
足し忘れると、設定を変えるたびに「設定の値が正しくありません」で断られる。`apps/web/src/lib/storedStore.sync.test.ts` がこの足し忘れを見つける
