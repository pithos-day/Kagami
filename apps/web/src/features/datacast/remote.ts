import { type MessageKey, t } from '../../i18n/index.ts';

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

/** キーボードのキー（KeyboardEvent.key）から、リモコンのキー。d はプレイヤーの実況コメントの切り替えに使うので割り当てない */
const keyboardRemoteKey = (key: string): number | undefined => {
  switch (key) {
    case 'ArrowUp':
      return RemoteKey.Up;
    case 'ArrowDown':
      return RemoteKey.Down;
    case 'ArrowLeft':
      return RemoteKey.Left;
    case 'ArrowRight':
      return RemoteKey.Right;
    case 'Enter':
      return RemoteKey.Enter;
    case 'Backspace':
      return RemoteKey.Back;
    case 'b':
    case 'B':
      return RemoteKey.Blue;
    case 'r':
    case 'R':
      return RemoteKey.Red;
    case 'g':
    case 'G':
      return RemoteKey.Green;
    case 'y':
    case 'Y':
      return RemoteKey.Yellow;
  }
  if (/^[0-9]$/.test(key)) return digitKey(Number(key));
  return undefined;
};

/**
 * キーボードで押したキーをデータ放送に渡すなら、そのリモコンのキー。渡さないなら undefined（プレイヤーの操作に使う）。
 * データ放送が見えているあいだだけ渡す。Enter はボタンにフォーカスがあればそのボタンを押すのに使う
 */
export const keyboardToRemote = (
  key: string,
  onButton: boolean,
  state: RemoteState | undefined,
): number | undefined => {
  if (!state?.visible) return undefined;
  const remote = keyboardRemoteKey(key);
  if (remote === undefined) return undefined;
  if (remote === RemoteKey.Enter && onButton) return undefined;
  if (remoteKeyDisabledReason(remote, state)) return undefined;
  return remote;
};

/** リモコンのボタンの名前と、対応するキーボードのキー */
export const REMOTE_LABELS: Record<number, { label: MessageKey; keyboard?: string }> = {
  [RemoteKey.Up]: { label: 'datacast.remote.up', keyboard: '↑' },
  [RemoteKey.Down]: { label: 'datacast.remote.down', keyboard: '↓' },
  [RemoteKey.Left]: { label: 'datacast.remote.left', keyboard: '←' },
  [RemoteKey.Right]: { label: 'datacast.remote.right', keyboard: '→' },
  [RemoteKey.Enter]: { label: 'datacast.remote.enter', keyboard: 'Enter' },
  [RemoteKey.Back]: { label: 'datacast.remote.back', keyboard: 'Backspace' },
  [RemoteKey.Blue]: { label: 'datacast.remote.blue', keyboard: 'B' },
  [RemoteKey.Red]: { label: 'datacast.remote.red', keyboard: 'R' },
  [RemoteKey.Green]: { label: 'datacast.remote.green', keyboard: 'G' },
  [RemoteKey.Yellow]: { label: 'datacast.remote.yellow', keyboard: 'Y' },
};
