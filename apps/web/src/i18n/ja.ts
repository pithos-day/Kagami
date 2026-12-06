/**
 * 日本語の表示文字列。画面に出す文言はキーで t() から呼び出す。
 * キーは「画面や機能.項目」のドット区切りにする。ほかの言語を足すときは
 * Record<MessageKey, string> で型を付けた辞書を作ると、訳し漏れが型エラーになる。
 * {name} の形のプレースホルダは t() の引数で置き換える。
 */
export const ja = {
  // 共通
  'common.loading': '読み込み中…',
  'common.delete': '削除',

  // ナビゲーション
  'nav.home': 'ホーム',
  'nav.guide': '番組表',
  'nav.reserves': '予約',
  'nav.recorded': '録画',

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
  'userMenu.mine': 'マイ録画',
  'userMenu.favorites': 'お気に入り',
  'userMenu.account': 'アカウント設定',
  'userMenu.appearance': '外観設定',
  'userMenu.appSettings': 'アプリの設定',
  'userMenu.antenna': 'アンテナ設定',
  'userMenu.logout': 'ログアウト',
  'role.admin': '管理者',
  'role.user': '一般ユーザー',

  // 録画
  'recorded.mine': 'マイ録画',
  'recorded.mine.empty': '自分が予約した録画はありません。',
  'recorded.favorites': 'お気に入り',
  'recorded.favorites.empty': 'お気に入りにした録画はありません。録画のページの☆で追加できます。',
  'recorded.count': '{count} 件',
  'recorded.favorite.add': 'お気に入りに追加',
  'recorded.favorite.remove': 'お気に入りから外す',
  'recorded.reservedBy': '予約',

  // アカウント設定
  'account.title': 'アカウント設定',
  'account.description': 'ほかのユーザーに見える名前とアイコン、ログインの設定です。',
  'account.profile': 'プロフィール',
  'account.profile.description': '予約や視聴中の表示で、ほかのユーザーにも見えます。',
  'account.avatar': 'アイコン',
  'account.avatar.pick': '画像を選ぶ',
  'account.avatar.reset': '初期アイコンに戻す',
  'account.displayName': '表示名',
  'account.displayName.hint': '空にするとログイン名を表示します。32 文字まで。',
  'account.save': '保存する',
  'account.saved': '保存しました',
  'account.password': 'パスワード',
  'account.password.description': '変更すると、ほかの端末ではログインし直しになります。',
  'account.password.current': '今のパスワード',
  'account.password.new': '新しいパスワード（8 文字以上）',
  'account.password.submit': '変更する',
  'account.password.changed': '変更しました',
  'account.info': 'アカウントの情報',
  'account.loginName': 'ログイン名',
  'account.role': '権限',

  // アプリの設定（管理者だけ）
  'appSettings.title': 'アプリの設定',
  'appSettings.description': 'すべてのユーザーに効く設定です。管理者だけが変えられます。',
  'appSettings.save': '保存する',
  'appSettings.saved': '保存しました',
  'appSettings.storage': '録画の容量',
  'appSettings.storage.description':
    '同じサーバーのほかのサービスの場所を残すために、録画の合計に上限を付けます。',
  'appSettings.storage.limit': '上限（GB）',
  'appSettings.storage.limit.hint': '0 で上限なし',
  'appSettings.storage.action': '上限を超えたとき',
  'appSettings.storage.action.block': '新しい録画を止める',
  'appSettings.storage.action.remove': '古い録画から消す',
  'appSettings.storage.action.warn': '表示だけ',
  'appSettings.storage.invalid': '0 以上の数を入れてください',
  'appSettings.users': 'ユーザー',
  'appSettings.users.count': 'ユーザー {count} 人',
  'appSettings.users.description': '権限の変更、パスワードの再設定、削除ができます。',
  'appSettings.users.lastAdmin': 'ただ 1 人の管理者なので、一般に変えたり削除したりできません',
  'appSettings.users.me': '自分',
  'appSettings.users.loginName': 'ログイン名 {name}',
  'appSettings.users.role': '権限',
  'appSettings.users.delete.title': '「{name}」を削除しますか？',
  'appSettings.users.delete.description': 'このユーザーはログインできなくなります。',
  'appSettings.users.resetPassword': 'パスワードを再設定',
  'appSettings.users.resetPassword.title': '「{name}」のパスワードを再設定',
  'appSettings.users.resetPassword.submit': '再設定',
  'appSettings.users.resetPassword.password': '新しいパスワード（8 文字以上）',
  'appSettings.newUser': 'ユーザーを追加',
  'appSettings.newUser.description':
    '追加したら、ログイン名と最初のパスワードを本人に伝えてください。',
  'appSettings.newUser.name': 'ログイン名',
  'appSettings.newUser.password': '最初のパスワード',
  'appSettings.newUser.password.hint': '8 文字以上。ログインしたあと本人に変えてもらいます。',
  'appSettings.newUser.role': '権限',
  'appSettings.newUser.role.user': '一般（予約と視聴）',
  'appSettings.newUser.role.admin': '管理者（削除・ルール・アプリの設定も）',
  'appSettings.newUser.submit': '追加する',

  // 外観設定
  'antenna.title': 'アンテナ設定',
  'antenna.description':
    'チャンネルを選ぶと、チューナーで受信して受信状況を測り続けます。アンテナの向きや配線を変えながら確かめてください。測っている間はチューナーを 1 本使います。',
  'antenna.channels': 'チャンネル',
  'antenna.errors': 'エラー',
  'antenna.measuring': '測定中…',
  'antenna.notMeasured': '未測定',
  'antenna.tuning': '選局しています…',
  'antenna.stop': '測定をやめる',
  'antenna.cn.off':
    'C/N を読む tuner-signal が設定されていないので、アンテナの本数はパケットのエラーから求めています。',
  'antenna.cn.unavailable': 'このチューナーの C/N を読めません。',
  'antenna.stat.tei': 'TEI',
  'antenna.elapsed': '受信を始めてから {seconds} 秒',
  'antenna.blocked.recording':
    '{channel}で「{name}」を録画中なので、チューナーが空いていません。録画が終わってから測ってください。',
  'antenna.blocked.viewing':
    '{channel}を視聴中の人がいるので、チューナーが空いていません。視聴が終わってから測ってください。',
  'appearance.title': '外観設定',
  'appearance.description': 'このブラウザでの表示の設定です。ほかの端末には反映されません。',
  'appearance.theme': 'テーマ',
  'appearance.theme.description': 'ライト・ダークを選ぶか、端末の設定に合わせます。',
  'appearance.theme.system': 'システムに合わせる',
  'appearance.theme.light': 'ライト',
  'appearance.theme.dark': 'ダーク',
  'appearance.comments': '実況コメント',
  'appearance.comments.description': 'プレイヤーに流すコメントの見た目です。',
  'appearance.comments.opacity': '不透明度',
  'appearance.comments.size': '文字の大きさ',
  'appearance.comments.preview': 'コメントの表示の例',
  'appearance.comments.heatmap': '録画にコメントの勢いのグラフを出す',
  'appearance.comments.heatmap.description':
    'コメントのある録画で、再生バーの上に盛り上がったところを山の形で表示します。',
  'appearance.reset': '既定に戻す',
  'appearance.player': 'プレイヤー',
  'appearance.player.description': '視聴と録画の再生に使うプレイヤーの設定です。',
  'appearance.player.screenshotClipboard': 'スクリーンショットをクリップボードにもコピーする',
  'appearance.player.screenshotClipboard.description':
    'プレイヤーのカメラのボタン（キーボードでは S）で撮った画像を、保存するのに加えてクリップボードにコピーします。',

  // プレイヤーの設定

  // 実況コメント
  'comments.show': 'コメントを流す',
  'comments.hide': 'コメントを消す',
  'comments.checking': 'NX-Jikkyo の番組情報を確認しています',
  'comments.unavailable.noProgram': '番組の情報がないため、コメントを表示できません',
  'comments.unavailable.notSimulcast':
    'NX-Jikkyo の対応局で同じ時間に放送していない番組のため、コメントを表示できません',
  'comments.unavailable.error': 'NX-Jikkyo の番組情報を取得できませんでした',
  'comments.source': '{name}の実況（NX-Jikkyo）',
  'comments.onAir.available': 'コメント実況あり',
  'comments.onAir.force': 'コメント実況あり：勢い {force} コメント/分',
  'comments.onAir.unavailable': 'コメント実況なし',
  'comments.checking.recorded': '保存したコメントを確認しています',
  'comments.recorded.pending': '録画が終わるとコメントを保存します',
  'comments.recorded.none':
    'この録画にはコメントがありません（録画中に NX-Jikkyo の対応局で同じ番組を放送していたときだけ保存します）',
  'comments.recorded.error': '保存したコメントを読み込めませんでした',
} as const;

export type MessageKey = keyof typeof ja;
