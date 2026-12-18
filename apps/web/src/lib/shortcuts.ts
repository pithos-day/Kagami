import type { MessageKey } from '../i18n/ja.ts';

/**
 * キーボードのショートカット。操作ごとの既定のキーと、どこで使えるか（プレイヤー・リモコン・データ放送）をここにまとめ、
 * 判定・表示・キー設定の画面はこの表から作る。
 *
 * キーは「修飾キー + キー」の文字列で持つ（例: `k`、`space`、`shift+arrowleft`）。
 * キーは KeyboardEvent.key を小文字にしたもの（スペースは `space`）で、修飾キーは ctrl・alt・shift の順に付ける。
 * Ctrl は macOS の ⌘ も同じに扱う
 */

/**
 * ショートカットを使う場所。datacast はプレイヤーでデータ放送が見えているあいだで、
 * そのあいだはデータ放送のキーをプレイヤーの操作より先に使う（features/datacast/remote.ts）
 */
export type ShortcutScope = 'player' | 'remote' | 'datacast';

type ShortcutDef = {
  label: MessageKey;
  /** 既定のキー（先頭をボタンのツールチップに出す） */
  keys: readonly string[];
  scopes: readonly ShortcutScope[];
  /** キーを押し続けたときに繰り返すか（シーク・音量・データ放送のキー） */
  repeat?: boolean;
};

const BOTH = ['player', 'remote'] as const;
const DATACAST = ['datacast'] as const;

/** 操作の一覧。並び順がキー設定の画面の並び順になる（server の shortcutCommands とも同じ） */
const DEFINITIONS = {
  playPause: { label: 'shortcut.playPause', keys: ['space', 'k'], scopes: BOTH },
  seekBack: { label: 'shortcut.seekBack', keys: ['arrowleft'], scopes: BOTH, repeat: true },
  seekForward: { label: 'shortcut.seekForward', keys: ['arrowright'], scopes: BOTH, repeat: true },
  live: { label: 'shortcut.live', keys: ['end'], scopes: BOTH },
  skipCm: { label: 'shortcut.skipCm', keys: ['n'], scopes: BOTH },
  volumeUp: { label: 'shortcut.volumeUp', keys: ['arrowup'], scopes: BOTH, repeat: true },
  volumeDown: { label: 'shortcut.volumeDown', keys: ['arrowdown'], scopes: BOTH, repeat: true },
  mute: { label: 'shortcut.mute', keys: ['m'], scopes: BOTH },
  captions: { label: 'shortcut.captions', keys: ['c'], scopes: BOTH },
  comments: { label: 'shortcut.comments', keys: ['d'], scopes: BOTH },
  fullscreen: { label: 'shortcut.fullscreen', keys: ['f'], scopes: ['player'] },
  pip: { label: 'shortcut.pip', keys: ['i'], scopes: ['player'] },
  screenshot: { label: 'shortcut.screenshot', keys: ['s'], scopes: ['player'] },
  clip: { label: 'shortcut.clip', keys: ['x'], scopes: ['player'] },
  // データ放送のリモコンのキー。d ボタンはデータ放送の出し入れなので、ここには置かない
  dataUp: { label: 'shortcut.dataUp', keys: ['arrowup'], scopes: DATACAST, repeat: true },
  dataDown: { label: 'shortcut.dataDown', keys: ['arrowdown'], scopes: DATACAST, repeat: true },
  dataLeft: { label: 'shortcut.dataLeft', keys: ['arrowleft'], scopes: DATACAST, repeat: true },
  dataRight: { label: 'shortcut.dataRight', keys: ['arrowright'], scopes: DATACAST, repeat: true },
  dataEnter: { label: 'shortcut.dataEnter', keys: ['enter'], scopes: DATACAST, repeat: true },
  dataBack: { label: 'shortcut.dataBack', keys: ['backspace'], scopes: DATACAST, repeat: true },
  dataBlue: { label: 'shortcut.dataBlue', keys: ['b'], scopes: DATACAST, repeat: true },
  dataRed: { label: 'shortcut.dataRed', keys: ['r'], scopes: DATACAST, repeat: true },
  dataGreen: { label: 'shortcut.dataGreen', keys: ['g'], scopes: DATACAST, repeat: true },
  dataYellow: { label: 'shortcut.dataYellow', keys: ['y'], scopes: DATACAST, repeat: true },
  // 数字。10〜12 はキーボードに当たるキーがないので、既定ではキーなし
  data0: { label: 'shortcut.data0', keys: ['0'], scopes: DATACAST, repeat: true },
  data1: { label: 'shortcut.data1', keys: ['1'], scopes: DATACAST, repeat: true },
  data2: { label: 'shortcut.data2', keys: ['2'], scopes: DATACAST, repeat: true },
  data3: { label: 'shortcut.data3', keys: ['3'], scopes: DATACAST, repeat: true },
  data4: { label: 'shortcut.data4', keys: ['4'], scopes: DATACAST, repeat: true },
  data5: { label: 'shortcut.data5', keys: ['5'], scopes: DATACAST, repeat: true },
  data6: { label: 'shortcut.data6', keys: ['6'], scopes: DATACAST, repeat: true },
  data7: { label: 'shortcut.data7', keys: ['7'], scopes: DATACAST, repeat: true },
  data8: { label: 'shortcut.data8', keys: ['8'], scopes: DATACAST, repeat: true },
  data9: { label: 'shortcut.data9', keys: ['9'], scopes: DATACAST, repeat: true },
  data10: { label: 'shortcut.data10', keys: [], scopes: DATACAST, repeat: true },
  data11: { label: 'shortcut.data11', keys: [], scopes: DATACAST, repeat: true },
  data12: { label: 'shortcut.data12', keys: [], scopes: DATACAST, repeat: true },
} as const satisfies Record<string, ShortcutDef>;

export type ShortcutCommand = keyof typeof DEFINITIONS;

/** データ放送のリモコンのキーの操作 */
export type DatacastCommand = {
  [K in ShortcutCommand]: (typeof DEFINITIONS)[K]['scopes'] extends typeof DATACAST ? K : never;
}[ShortcutCommand];

export const SHORTCUT_COMMANDS = Object.keys(DEFINITIONS) as ShortcutCommand[];

export const shortcutDef = (command: ShortcutCommand): ShortcutDef => DEFINITIONS[command];

/** 1 つの操作に割り当てられるキーの数 */
export const MAX_KEYS_PER_COMMAND = 3;
/** キー 1 つの文字列の長さの上限（server と同じ） */
const MAX_BINDING_LENGTH = 32;

/** 既定から変えた操作だけのキー（アカウントに保存する値）。空の配列はキーなし */
export type ShortcutOverrides = Partial<Record<ShortcutCommand, readonly string[]>>;
/** 操作ごとのいまのキー */
export type ShortcutBindings = Record<ShortcutCommand, readonly string[]>;

/** 既定から変えた分を当てた、操作ごとのキー */
export const resolveBindings = (overrides: ShortcutOverrides): ShortcutBindings =>
  Object.fromEntries(
    SHORTCUT_COMMANDS.map((c) => [c, overrides[c] ?? DEFINITIONS[c].keys]),
  ) as ShortcutBindings;

const MODIFIERS = ['ctrl', 'alt', 'shift'] as const;

/** キーの文字列を修飾キーとキーに分ける */
const splitBinding = (binding: string) => {
  let rest = binding;
  const mods = { ctrl: false, alt: false, shift: false };
  for (const mod of MODIFIERS) {
    if (rest.startsWith(`${mod}+`) && rest.length > mod.length + 1) {
      mods[mod] = true;
      rest = rest.slice(mod.length + 1);
    }
  }
  return { ...mods, key: rest };
};

/** KeyboardEvent のうち、キーの判定に使うもの（テストから素のオブジェクトを渡せるようにする） */
export type KeyInput = {
  key: string;
  ctrlKey: boolean;
  metaKey: boolean;
  altKey: boolean;
  shiftKey: boolean;
};

const MODIFIER_KEYS = new Set(['Control', 'Shift', 'Alt', 'Meta', 'AltGraph', 'CapsLock']);
/** 割り当てられないキー（Tab はフォーカスの移動、Esc はキー設定の取り消しに使う） */
const RESERVED_KEYS = new Set(['tab', 'escape']);

/**
 * 押したキーをキーの文字列にする。修飾キーだけ・IME の変換中・判別できないキーは undefined
 */
export const bindingFromEvent = (e: KeyInput): string | undefined => {
  if (MODIFIER_KEYS.has(e.key)) return undefined;
  const key = e.key === ' ' ? 'space' : e.key.toLowerCase();
  if (!key || key === 'process' || key === 'dead' || key === 'unidentified') return undefined;
  const mods = [
    (e.ctrlKey || e.metaKey) && 'ctrl',
    e.altKey && 'alt',
    e.shiftKey && 'shift',
  ].filter(Boolean);
  return [...mods, key].join('+');
};

/** キー設定で、このキーを割り当てられない理由 */
export const bindingRejectReason = (binding: string): MessageKey | undefined => {
  const { key } = splitBinding(binding);
  if (RESERVED_KEYS.has(key)) return 'keyboard.reserved';
  if (binding.length > MAX_BINDING_LENGTH) return 'keyboard.tooLong';
  return undefined;
};

/** 押したキーに割り当てた操作。scope で使えない操作は選ばない */
export const commandForKey = (
  e: KeyInput & { repeat?: boolean },
  bindings: ShortcutBindings,
  scope: ShortcutScope,
): ShortcutCommand | undefined => {
  const binding = bindingFromEvent(e);
  if (!binding) return undefined;
  return SHORTCUT_COMMANDS.find((c) => {
    const def: ShortcutDef = DEFINITIONS[c];
    return def.scopes.includes(scope) && (!e.repeat || def.repeat) && bindings[c].includes(binding);
  });
};

/**
 * ほかの操作で同じキーを使っていれば、その操作。
 * 使う場所が重ならない操作どうしなら同じキーでもよい（プレイヤーとリモコンは同時に使わない。
 * データ放送のキーは、データ放送が見えているあいだプレイヤーの操作より先に使う）
 */
export const bindingConflict = (
  bindings: ShortcutBindings,
  command: ShortcutCommand,
  binding: string,
): ShortcutCommand | undefined => {
  const scopes: readonly ShortcutScope[] = DEFINITIONS[command].scopes;
  return SHORTCUT_COMMANDS.find((c) => {
    if (c === command || !bindings[c].includes(binding)) return false;
    const other: readonly ShortcutScope[] = DEFINITIONS[c].scopes;
    return other.some((s) => scopes.includes(s));
  });
};

const sameKeys = (a: readonly string[], b: readonly string[]) =>
  a.length === b.length && a.every((k, i) => k === b[i]);

/** command のキーを keys にした、既定から変えた分（既定と同じなら消す） */
export const withBindings = (
  overrides: ShortcutOverrides,
  command: ShortcutCommand,
  keys: readonly string[],
): ShortcutOverrides => {
  const { [command]: _, ...rest } = overrides;
  return sameKeys(keys, DEFINITIONS[command].keys) ? rest : { ...rest, [command]: keys };
};

const isBinding = (v: unknown): v is string =>
  typeof v === 'string' &&
  v.length > 0 &&
  v.length <= MAX_BINDING_LENGTH &&
  splitBinding(v).key.length > 0;

/** 保存された値を読む。壊れた項目・知らない操作は捨てる（その操作は既定のキーになる） */
export const parseShortcutOverrides = (stored: string | null): ShortcutOverrides => {
  if (!stored) return {};
  let parsed: unknown;
  try {
    parsed = JSON.parse(stored);
  } catch {
    return {};
  }
  if (typeof parsed !== 'object' || parsed === null || Array.isArray(parsed)) return {};
  const out: ShortcutOverrides = {};
  for (const command of SHORTCUT_COMMANDS) {
    const value = (parsed as Record<string, unknown>)[command];
    if (!Array.isArray(value) || value.length > MAX_KEYS_PER_COMMAND) continue;
    if (!value.every(isBinding)) continue;
    out[command] = [...new Set(value)];
  }
  return out;
};

const KEY_LABELS: Record<string, string> = {
  space: 'Space',
  arrowleft: '←',
  arrowright: '→',
  arrowup: '↑',
  arrowdown: '↓',
  enter: 'Enter',
  backspace: 'Backspace',
  delete: 'Delete',
  home: 'Home',
  end: 'End',
  pageup: 'PageUp',
  pagedown: 'PageDown',
  insert: 'Insert',
};

const isMac = () => typeof navigator !== 'undefined' && /Mac|iPhone|iPad/.test(navigator.userAgent);

/** キーを、キーキャップ 1 つずつの表示に分ける（["Ctrl", "Shift", "←"]） */
export const bindingParts = (binding: string, mac = isMac()): string[] => {
  const { key, ctrl, alt, shift } = splitBinding(binding);
  const label =
    KEY_LABELS[key] ??
    (key.length === 1 ? key.toUpperCase() : key[0]?.toUpperCase() + key.slice(1));
  return [
    ...(ctrl ? [mac ? '⌘' : 'Ctrl'] : []),
    ...(alt ? [mac ? '⌥' : 'Alt'] : []),
    ...(shift ? [mac ? '⇧' : 'Shift'] : []),
    label,
  ];
};

/** キーの表示（Ctrl+Shift+←） */
export const bindingLabel = (binding: string, mac = isMac()) =>
  bindingParts(binding, mac).join(mac ? '' : '+');

/** ボタンのツールチップ。キーがあれば「ラベル（キー）」にする */
export const withShortcut = (
  label: string,
  bindings: ShortcutBindings,
  command: ShortcutCommand,
) => {
  const first = bindings[command][0];
  return first ? `${label}（${bindingLabel(first)}）` : label;
};

/**
 * キーを文字の入力やその要素の操作に使う要素か（入力欄・選択・スライダー）。
 * PiP の小窓の要素は別の window のものなので、instanceof ではなく tagName で見る
 */
export const isTypingTarget = (target: EventTarget | null) => {
  const el = target as (Element & { isContentEditable?: boolean }) | null;
  if (!el?.tagName) return false;
  if (el.tagName === 'INPUT' || el.tagName === 'TEXTAREA' || el.tagName === 'SELECT') return true;
  if (el.isContentEditable) return true;
  return el.closest?.('[role="slider"]') != null;
};
