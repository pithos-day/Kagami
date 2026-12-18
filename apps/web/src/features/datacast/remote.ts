import { type MessageKey, t } from '../../i18n/index.ts';
import {
  bindingFromEvent,
  commandForKey,
  type DatacastCommand,
  type KeyInput,
  type ShortcutBindings,
} from '../../lib/shortcuts.ts';

/**
 * データ放送のリモコンのキー。値は web-bml の AribKeyCode と同じ（STD-B24 のキー番号）。
 * web-bml は AribKeyCode を型としてしか公開していないので、ここで持つ
 */
export const RemoteKey = {
  Up: 1,
  Down: 2,
  Left: 3,
  Right: 4,
  Enter: 18,
  Back: 19,
  Data: 20,
  Blue: 21,
  Red: 22,
  Green: 23,
  Yellow: 24,
} as const;

/** 数字キー（0〜12） */
export const digitKey = (n: number) => 5 + n;

/** 文書がどのキーを使うか（BML の used-key-list。web-bml の KeyGroup） */
export type KeyGroup =
  | 'basic'
  | 'data-button'
  | 'numeric-tuning'
  | 'other-tuning'
  | 'special-1'
  | 'special-2';

/** キーが属するグループ（TR-B14 第二分冊 5.3.1 表 5-5）。d ボタンはいつでも使える */
const keyGroup = (key: number): KeyGroup | undefined => {
  if (key === RemoteKey.Data) return undefined;
  if (key >= RemoteKey.Blue && key <= RemoteKey.Yellow) return 'data-button';
  if (key >= digitKey(0) && key <= digitKey(12)) return 'numeric-tuning';
  return 'basic';
};

/** いまの文書の状態（DataBroadcast が知らせる） */
export type RemoteState = {
  /** 文書を開いたか */
  loaded: boolean;
  /** 文書が見えているか（隠れているあいだは d ボタンだけ受ける） */
  visible: boolean;
  /** 文書が使うキーのグループ */
  usedKeys: ReadonlySet<KeyGroup>;
};

/**
 * d 以外のキーを押せない理由。押せるなら undefined。
 * 隠れているデータ放送は、テレビと同じく d ボタンしか受けない。
 * state が undefined なのはデータ放送を出していないとき
 */
export const remoteKeyDisabledReason = (
  key: number,
  state: RemoteState | undefined,
): string | undefined => {
  if (!state) return t('datacast.remote.closed');
  if (!state.loaded) return t('datacast.remote.loading');
  if (key === RemoteKey.Data) return undefined;
  if (!state.visible) return t('datacast.remote.hidden');
  const group = keyGroup(key);
  if (group && !state.usedKeys.has(group)) return t('datacast.remote.unused');
  return undefined;
};

/**
 * リモコンの d ボタンで何をするか。テレビの d ボタンと同じく、1 つのボタンで出し入れする
 * - open: 受信を始めて出す（出るまで d を自動で押す）
 * - close: 閉じて受信をやめる（出ているとき、読み込みを待っているとき）
 * - press: 文書に d を送る（開いているのに隠れているとき。自動で出しきれなかった局や、番組が変わって最初の文書に戻ったとき）
 */
export const dataButtonAction = (state: RemoteState | undefined): 'open' | 'close' | 'press' => {
  if (!state) return 'open';
  if (state.loaded && !state.visible) return 'press';
  return 'close';
};

/** キー設定の操作（lib/shortcuts.ts）と、リモコンのキー。d はデータ放送の出し入れなので、キーボードには割り当てない */
const COMMAND_KEYS: Record<DatacastCommand, number> = {
  dataUp: RemoteKey.Up,
  dataDown: RemoteKey.Down,
  dataLeft: RemoteKey.Left,
  dataRight: RemoteKey.Right,
  dataEnter: RemoteKey.Enter,
  dataBack: RemoteKey.Back,
  dataBlue: RemoteKey.Blue,
  dataRed: RemoteKey.Red,
  dataGreen: RemoteKey.Green,
  dataYellow: RemoteKey.Yellow,
  data0: digitKey(0),
  data1: digitKey(1),
  data2: digitKey(2),
  data3: digitKey(3),
  data4: digitKey(4),
  data5: digitKey(5),
  data6: digitKey(6),
  data7: digitKey(7),
  data8: digitKey(8),
  data9: digitKey(9),
  data10: digitKey(10),
  data11: digitKey(11),
  data12: digitKey(12),
};

const isDatacastCommand = (command: string): command is DatacastCommand => command in COMMAND_KEYS;

const KEY_COMMANDS = new Map(
  (Object.entries(COMMAND_KEYS) as [DatacastCommand, number][]).map(([c, key]) => [key, c]),
);

/** リモコンのキーに当たる、キー設定の操作（ボタンにいまのキーを添えるのに使う） */
export const remoteKeyCommand = (key: number): DatacastCommand | undefined => KEY_COMMANDS.get(key);

/**
 * キーボードで押したキーをデータ放送に渡すなら、そのリモコンのキー。渡さないなら undefined（プレイヤーの操作に使う）。
 * データ放送が見えているあいだだけ渡す。ボタンにフォーカスがあるときの Enter と Space は、そのボタンを押すのに使う
 */
export const keyboardToRemote = (
  e: KeyInput & { repeat?: boolean },
  onButton: boolean,
  state: RemoteState | undefined,
  bindings: ShortcutBindings,
): number | undefined => {
  if (!state?.visible) return undefined;
  const binding = bindingFromEvent(e);
  if (onButton && (binding === 'enter' || binding === 'space')) return undefined;
  const command = commandForKey(e, bindings, 'datacast');
  if (!command || !isDatacastCommand(command)) return undefined;
  const remote = COMMAND_KEYS[command];
  if (remoteKeyDisabledReason(remote, state)) return undefined;
  return remote;
};

/** リモコンのボタンの名前 */
export const REMOTE_LABELS: Record<number, MessageKey> = {
  [RemoteKey.Up]: 'datacast.remote.up',
  [RemoteKey.Down]: 'datacast.remote.down',
  [RemoteKey.Left]: 'datacast.remote.left',
  [RemoteKey.Right]: 'datacast.remote.right',
  [RemoteKey.Enter]: 'datacast.remote.enter',
  [RemoteKey.Back]: 'datacast.remote.back',
  [RemoteKey.Blue]: 'datacast.remote.blue',
  [RemoteKey.Red]: 'datacast.remote.red',
  [RemoteKey.Green]: 'datacast.remote.green',
  [RemoteKey.Yellow]: 'datacast.remote.yellow',
};
