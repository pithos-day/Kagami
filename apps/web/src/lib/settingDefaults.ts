import type { CommentColumns } from '../features/jikkyo/commentList.ts';
import type { CommentAppearance } from '../features/jikkyo/commentStyle.ts';
import type { ScreenshotOverlay } from '../features/player/playerPrefs.ts';
import type { Wave } from './channels.ts';
import type { CmEffect } from './cmEffect.ts';
import type { NotificationKinds } from './notificationSetting.ts';
import type { ShortcutOverrides } from './shortcuts.ts';
import type { ThemeSetting } from './theme.ts';

/** 設定ごとの値の型（キーはブラウザの保存先と同じ。アカウントに保存する設定は server の preferenceValidators とも同じ） */
type SettingValues = {
  'kagami.theme': ThemeSetting;
  'kagami.captions': boolean;
  'kagami.comments': boolean;
  'kagami.showSubChannels': boolean;
  'kagami.hiddenChannels': readonly number[];
  'kagami.guide.pxPerMinute': number;
  'kagami.guide.wave': Wave;
  'kagami.player.clock': boolean;
  'kagami.player.beforeProgram': boolean;
  'kagami.player.unrecorded': boolean;
  'kagami.player.cmDetection': boolean;
  'kagami.player.cmEffect': CmEffect;
  'kagami.player.autoSkipCm': boolean;
  'kagami.screenshot.overlay': ScreenshotOverlay;
  'kagami.screenshot.clipboard': boolean;
  'kagami.commentAppearance': CommentAppearance;
  'kagami.commentList.open': boolean;
  'kagami.commentList.columns': CommentColumns;
  'kagami.experimental.show': boolean;
  'kagami.datacast.remoteExpanded': boolean;
  'kagami.tv.syncDelay': number;
  'kagami.tv.preview': boolean;
  'kagami.shortcuts': ShortcutOverrides;
  'kagami.notifications': NotificationKinds;
};

export type SettingKey = keyof SettingValues;

/** on / off の設定のキー */
export type FlagKey = {
  [K in SettingKey]: SettingValues[K] extends boolean ? K : never;
}[SettingKey];

/**
 * 設定の既定値。ユーザーがまだ変えていない設定（保存された値が壊れているときも）はこの値になる。
 * 既定を変えるときはここだけ直す（ja.ts の文言と同じく、各画面には書かない）。
 * テーマの既定は index.html の先頭のスクリプトにも同じ判定がある
 */
export const settingDefaults: { readonly [K in SettingKey]: Readonly<SettingValues[K]> } = {
  // 外観
  'kagami.theme': 'system',
  'kagami.showSubChannels': false,
  // 番組表や放送中の一覧に出さないチャンネルの ID
  'kagami.hiddenChannels': [],
  'kagami.experimental.show': false,
  // 番組表の 1 分あたりの高さ（px）。番組表でピンチや Ctrl+ホイールで変える（このブラウザに覚える）
  'kagami.guide.pxPerMinute': 3,
  // 番組表に出す放送波（このブラウザに覚える）。その放送波のチャンネルがなければ、あるものを出す
  'kagami.guide.wave': 'GR',

  // プレイヤー
  'kagami.captions': false,
  // 録画で放送当時の時刻を右上に出すか
  'kagami.player.clock': false,
  // ライブで、放送中の番組の開始より前（巻き戻せる前の番組）を再生バーとコメントリストに出すか
  'kagami.player.beforeProgram': true,
  // 録画で、録っていない部分まで再生バーを伸ばすか
  'kagami.player.unrecorded': true,
  // CM の区間を使うか（再生バーの印、「CM をスキップ」、自動スキップ、CM の間の音量と明るさ）
  'kagami.player.cmDetection': true,
  // CM の区間を再生している間の音量と明るさ（%）。100 なら変えない。
  // 明るさは控えめに下げる（暗くしすぎると、機能を知らない人に故障に見え、本編を CM と取り違えたときにも目立つ）
  'kagami.player.cmEffect': { volume: 30, brightness: 70 },
  // 録画やタイムシフトで、CM の区間に入ったら終わりまで自動で飛ばすか
  'kagami.player.autoSkipCm': false,
  // スクリーンショットに重ねるもの（どれもプレイヤーで表示しているときだけ重ねる）
  'kagami.screenshot.overlay': { captions: true, comments: true, clock: true },
  'kagami.screenshot.clipboard': false,
  'kagami.datacast.remoteExpanded': false,

  // キーボード
  // ショートカットのうち、既定から変えた分（既定のキーは lib/shortcuts.ts）
  'kagami.shortcuts': {},

  // 通知
  // 受け取る通知の種類。保存していない種類は、server も受け取るものとして扱う（push.go の wantsNotification）
  'kagami.notifications': { recordFailed: true, conflict: true, storage: true },

  // TV
  // TV の映像が、再生している位置より遅れて画面に出る時間（ミリ秒。TV の外観設定。手元の画面で TV と同じ場面を流すときに引く）
  'kagami.tv.syncDelay': 0,
  // リモコンに TV と同じ場面の映像を出すか（このブラウザに覚える）
  'kagami.tv.preview': false,

  // 実況コメント
  'kagami.comments': false,
  'kagami.commentAppearance': {
    opacity: 0.7,
    scale: 1,
    heatmap: true,
    colors: true,
    sizes: true,
    positions: true,
  },
  'kagami.commentList.open': false,
  'kagami.commentList.columns': {
    no: false,
    icon: false,
    name: false,
    userId: false,
    badge: false,
    time: true,
  },
};

/**
 * TV の外観設定にできる項目（server の tvPreferenceKeys と同じ）。キーと値の形はアカウントに保存する設定と同じで、
 * TV ごとに保存した値がなければ、上の既定になる
 */
export const tvPreferenceKeys = [
  'kagami.commentAppearance',
  'kagami.player.cmDetection',
  'kagami.player.cmEffect',
  'kagami.player.autoSkipCm',
  'kagami.player.clock',
] as const satisfies readonly SettingKey[];
