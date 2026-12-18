import { describe, expect, it } from 'vitest';
import preferencesGo from '../../../server/internal/store/preferences.go?raw';
import {
  bindingConflict,
  bindingFromEvent,
  bindingLabel,
  bindingRejectReason,
  commandForKey,
  isTypingTarget,
  type KeyInput,
  parseShortcutOverrides,
  resolveBindings,
  SHORTCUT_COMMANDS,
  withBindings,
} from './shortcuts.ts';

const key = (k: string, mods: Partial<KeyInput> = {}): KeyInput => ({
  key: k,
  ctrlKey: false,
  metaKey: false,
  altKey: false,
  shiftKey: false,
  ...mods,
});

const defaults = resolveBindings({});

describe('bindingFromEvent', () => {
  it('キーを小文字にし、修飾キーを ctrl・alt・shift の順に付ける', () => {
    expect(bindingFromEvent(key('K', { shiftKey: true }))).toBe('shift+k');
    expect(bindingFromEvent(key('ArrowLeft', { altKey: true, ctrlKey: true }))).toBe(
      'ctrl+alt+arrowleft',
    );
    expect(bindingFromEvent(key(' '))).toBe('space');
  });

  it('macOS の ⌘ は Ctrl と同じに扱う', () => {
    expect(bindingFromEvent(key('s', { metaKey: true }))).toBe('ctrl+s');
  });

  it('修飾キーだけ・IME の変換中は割り当てない', () => {
    expect(bindingFromEvent(key('Shift', { shiftKey: true }))).toBeUndefined();
    expect(bindingFromEvent(key('Process'))).toBeUndefined();
  });
});

describe('commandForKey', () => {
  it('既定のキーで操作を選ぶ', () => {
    expect(commandForKey(key(' '), defaults, 'player')).toBe('playPause');
    expect(commandForKey(key('k'), defaults, 'player')).toBe('playPause');
    expect(commandForKey(key('ArrowRight'), defaults, 'remote')).toBe('seekForward');
  });

  it('修飾キーまで同じときだけ選ぶ（Ctrl+S はブラウザの保存に任せる）', () => {
    expect(commandForKey(key('s', { ctrlKey: true }), defaults, 'player')).toBeUndefined();
    expect(commandForKey(key('S', { shiftKey: true }), defaults, 'player')).toBeUndefined();
  });

  it('その場所で使えない操作は選ばない', () => {
    expect(commandForKey(key('f'), defaults, 'player')).toBe('fullscreen');
    expect(commandForKey(key('f'), defaults, 'remote')).toBeUndefined();
  });

  it('押し続けて繰り返すのは、シークと音量だけ', () => {
    expect(commandForKey({ ...key('ArrowLeft'), repeat: true }, defaults, 'player')).toBe(
      'seekBack',
    );
    expect(commandForKey({ ...key('m'), repeat: true }, defaults, 'player')).toBeUndefined();
  });

  it('変えたキーを使い、キーをなくした操作は選ばない', () => {
    const bindings = resolveBindings({ mute: ['shift+m'], playPause: [] });
    expect(commandForKey(key('m'), bindings, 'player')).toBeUndefined();
    expect(commandForKey(key('M', { shiftKey: true }), bindings, 'player')).toBe('mute');
    expect(commandForKey(key(' '), bindings, 'player')).toBeUndefined();
  });
});

describe('bindingConflict', () => {
  it('ほかの操作で使っているキーなら、その操作', () => {
    expect(bindingConflict(defaults, 'mute', 'k')).toBe('playPause');
    expect(bindingConflict(defaults, 'mute', 'm')).toBeUndefined();
    expect(bindingConflict(defaults, 'mute', 'q')).toBeUndefined();
  });

  it('使う場所が重ならない操作どうしは、同じキーでもよい', () => {
    // fullscreen（プレイヤーだけ）と screenshot（プレイヤーだけ）は重なる
    expect(bindingConflict(defaults, 'fullscreen', 's')).toBe('screenshot');
  });

  it('データ放送のキーは、プレイヤーの操作と同じキーでもよい。データ放送どうしは重ねない', () => {
    // 矢印は既定でシーク・音量にもデータ放送にも使う
    expect(bindingConflict(defaults, 'dataUp', 'arrowleft')).toBe('dataLeft');
    expect(bindingConflict(defaults, 'dataBlue', 'm')).toBeUndefined();
    expect(bindingConflict(defaults, 'mute', 'b')).toBeUndefined();
    expect(commandForKey(key('ArrowLeft'), defaults, 'player')).toBe('seekBack');
    expect(commandForKey(key('ArrowLeft'), defaults, 'datacast')).toBe('dataLeft');
  });
});

describe('bindingRejectReason', () => {
  it('Tab と Esc は割り当てない', () => {
    expect(bindingRejectReason('tab')).toBe('keyboard.reserved');
    expect(bindingRejectReason('shift+escape')).toBe('keyboard.reserved');
    expect(bindingRejectReason('q')).toBeUndefined();
  });
});

describe('withBindings', () => {
  it('既定と同じに戻したら、変えた分から消す', () => {
    const changed = withBindings({}, 'mute', ['q']);
    expect(changed).toEqual({ mute: ['q'] });
    expect(withBindings(changed, 'mute', ['m'])).toEqual({});
  });

  it('キーをなくしたら空の配列で持つ', () => {
    expect(withBindings({}, 'clip', [])).toEqual({ clip: [] });
  });
});

describe('parseShortcutOverrides', () => {
  it('壊れた値・知らない操作・多すぎるキーは捨てる', () => {
    expect(parseShortcutOverrides(null)).toEqual({});
    expect(parseShortcutOverrides('{')).toEqual({});
    expect(parseShortcutOverrides('[]')).toEqual({});
    expect(
      parseShortcutOverrides(
        JSON.stringify({
          mute: ['q'],
          clip: [],
          unknown: ['z'],
          pip: ['a', 'b', 'c', 'd'],
          captions: [1],
        }),
      ),
    ).toEqual({ mute: ['q'], clip: [] });
  });
});

describe('bindingLabel', () => {
  it('キーキャップの表示にする', () => {
    expect(bindingLabel('space', false)).toBe('Space');
    expect(bindingLabel('ctrl+shift+arrowleft', false)).toBe('Ctrl+Shift+←');
    expect(bindingLabel('ctrl+k', true)).toBe('⌘K');
    expect(bindingLabel('shift++', false)).toBe('Shift++');
  });
});

describe('isTypingTarget', () => {
  /** 要素の代わり（テストは DOM なしで動く） */
  const el = (tagName: string, { slider = false, editable = false } = {}) =>
    ({
      tagName,
      isContentEditable: editable,
      closest: (selector: string) => (slider && selector === '[role="slider"]' ? {} : null),
    }) as unknown as EventTarget;

  it('入力欄とスライダーでは、キーを奪わない', () => {
    expect(isTypingTarget(el('INPUT'))).toBe(true);
    expect(isTypingTarget(el('TEXTAREA'))).toBe(true);
    expect(isTypingTarget(el('DIV', { editable: true }))).toBe(true);
    expect(isTypingTarget(el('SPAN', { slider: true }))).toBe(true);
    expect(isTypingTarget(el('BUTTON'))).toBe(false);
    expect(isTypingTarget(null)).toBe(false);
  });
});

describe('server と同じ操作', () => {
  it('server の shortcutCommands と、操作の一覧が同じ（違うと保存が断られる）', () => {
    const block = preferencesGo.match(/var shortcutCommands = map\[string\]bool\{([^}]*)\}/)?.[1];
    const server = [...(block ?? '').matchAll(/"([^"]+)":/g)].map((m) => m[1]);
    expect(server.sort()).toEqual([...SHORTCUT_COMMANDS].sort());
  });
});
