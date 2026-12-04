/**
 * 日本語の表示文字列。画面に出す文言はキーで t() から呼び出す。
 * キーは「画面や機能.項目」のドット区切りにする。ほかの言語を足すときは
 * Record<MessageKey, string> で型を付けた辞書を作ると、訳し漏れが型エラーになる。
 * {name} の形のプレースホルダは t() の引数で置き換える。
 */
export const ja = {
  // ナビゲーション
  'nav.home': 'ホーム',
  'nav.guide': '番組表',
  'nav.reserves': '予約',
  'nav.rules': 'ルール',
  'nav.recorded': '録画',
  'nav.users': 'ユーザー',

  // フッター・このアプリについて
  'footer.version': 'v{version}',
  'about.title': 'このアプリについて',
  'about.description':
    'Mirakurun と EPGStation の上で動く、テレビの視聴と録画予約のためのフロントエンドです。',
  'about.basedOn': 'Kagami をもとにしています。',
  'about.version': 'バージョン',
  'about.source': 'ソースコード',
  'about.credits': '使っているサービス・ソフトウェア',
  'about.credits.epgstation': '録画と番組表',
  'about.credits.mirakurun': 'チューナーの管理と放送の受信',
  'about.credits.nxJikkyo': '実況コメント',

  // ユーザーメニュー
  'userMenu.open': 'ユーザーメニューを開く',
  'userMenu.account': 'アカウント設定',
  'userMenu.appearance': '外観設定',
  'userMenu.logout': 'ログアウト',
  'role.admin': '管理者',
  'role.user': '一般ユーザー',

  // 外観設定
  'appearance.title': '外観設定',
  'appearance.theme': 'テーマ',
  'appearance.theme.description': 'このブラウザでの表示に使います。',
  'appearance.theme.system': 'システムに合わせる',
  'appearance.theme.light': 'ライト',
  'appearance.theme.dark': 'ダーク',
  'appearance.comments': '実況コメント',
  'appearance.comments.description':
    'プレイヤーに流すコメントの見た目です。このブラウザでの表示に使います。',
  'appearance.comments.opacity': '不透明度',
  'appearance.comments.size': '文字の大きさ',
  'appearance.comments.preview': 'コメントの表示の例',
  'appearance.reset': '既定に戻す',

  // プレイヤーの設定
  'player.commentDelay': 'コメントのずれ',
  'player.commentDelay.seconds': 'コメントをずらす秒数',
  'player.commentDelay.unit': '秒',
  'player.commentDelay.hint': 'プラスで遅く、マイナスで早く',
  'player.commentDelay.reset': '0 に戻す',

  // 実況コメント
  'comments.show': 'コメントを流す',
  'comments.hide': 'コメントを消す',
  'comments.checking': 'NX-Jikkyo の番組情報を確認しています',
  'comments.unavailable.noProgram': '番組の情報がないため、コメントを表示できません',
  'comments.unavailable.notSimulcast':
    'NX-Jikkyo の対応局で同じ時間に放送していない番組のため、コメントを表示できません',
  'comments.unavailable.error': 'NX-Jikkyo の番組情報を取得できませんでした',
  'comments.source': '{name}の実況（NX-Jikkyo）',
  'comments.checking.recorded': '保存したコメントを確認しています',
  'comments.recorded.pending': '録画が終わるとコメントを保存します',
  'comments.recorded.none':
    'この録画にはコメントがありません（録画中に NX-Jikkyo の対応局で同じ番組を放送していたときだけ保存します）',
  'comments.recorded.error': '保存したコメントを読み込めませんでした',
} as const;

export type MessageKey = keyof typeof ja;
