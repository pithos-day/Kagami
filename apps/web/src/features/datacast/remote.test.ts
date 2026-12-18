import { describe, expect, it } from 'vitest';
import { type KeyInput, resolveBindings } from '../../lib/shortcuts.ts';
import {
  dataButtonAction,
  digitKey,
  type KeyGroup,
  keyboardToRemote,
  RemoteKey,
  type RemoteState,
  remoteKeyCommand,
  remoteKeyDisabledReason,
} from './remote.ts';

const state = (patch: Partial<RemoteState> = {}): RemoteState => ({
  loaded: true,
  visible: true,
  usedKeys: new Set<KeyGroup>(['basic', 'data-button']),
  ...patch,
});

describe('remoteKeyDisabledReason', () => {
  it('出していない・文書を開くまでは押せない', () => {
    expect(remoteKeyDisabledReason(RemoteKey.Enter, undefined)).toBeDefined();
    expect(remoteKeyDisabledReason(RemoteKey.Enter, state({ loaded: false }))).toBeDefined();
  });

  it('隠れているあいだは d ボタンだけ押せる', () => {
    const hidden = state({ visible: false });
    expect(remoteKeyDisabledReason(RemoteKey.Data, hidden)).toBeUndefined();
    expect(remoteKeyDisabledReason(RemoteKey.Enter, hidden)).toBeDefined();
    expect(remoteKeyDisabledReason(RemoteKey.Blue, hidden)).toBeDefined();
  });

  it('文書が使わないグループのキーは押せない', () => {
    const s = state();
    expect(remoteKeyDisabledReason(RemoteKey.Up, s)).toBeUndefined();
    expect(remoteKeyDisabledReason(RemoteKey.Back, s)).toBeUndefined();
    expect(remoteKeyDisabledReason(RemoteKey.Yellow, s)).toBeUndefined();
    expect(remoteKeyDisabledReason(digitKey(1), s)).toBeDefined();
    expect(
      remoteKeyDisabledReason(digitKey(12), state({ usedKeys: new Set(['numeric-tuning']) })),
    ).toBeUndefined();
    expect(
      remoteKeyDisabledReason(RemoteKey.Red, state({ usedKeys: new Set(['basic']) })),
    ).toBeDefined();
  });
});

const key = (k: string, mods: Partial<KeyInput> = {}): KeyInput => ({
  key: k,
  ctrlKey: false,
  metaKey: false,
  altKey: false,
  shiftKey: false,
  ...mods,
});

const defaults = resolveBindings({});

describe('keyboardToRemote', () => {
  it('見えているあいだは、矢印・Enter・Backspace・色を渡す', () => {
    const s = state();
    expect(keyboardToRemote(key('ArrowLeft'), false, s, defaults)).toBe(RemoteKey.Left);
    expect(keyboardToRemote(key('Enter'), false, s, defaults)).toBe(RemoteKey.Enter);
    expect(keyboardToRemote(key('Backspace'), false, s, defaults)).toBe(RemoteKey.Back);
    expect(keyboardToRemote(key('g'), false, s, defaults)).toBe(RemoteKey.Green);
  });

  it('隠れている・開いていないときは渡さない（シークなどプレイヤーの操作に使う）', () => {
    expect(
      keyboardToRemote(key('ArrowLeft'), false, state({ visible: false }), defaults),
    ).toBeUndefined();
    expect(keyboardToRemote(key('ArrowLeft'), false, undefined, defaults)).toBeUndefined();
  });

  it('プレイヤーのほかのキーと d は渡さない', () => {
    expect(keyboardToRemote(key('d'), false, state(), defaults)).toBeUndefined();
    expect(keyboardToRemote(key(' '), false, state(), defaults)).toBeUndefined();
    expect(keyboardToRemote(key('m'), false, state(), defaults)).toBeUndefined();
  });

  it('修飾キーまで同じときだけ渡す（Ctrl+R はブラウザの再読み込みに任せる）', () => {
    expect(keyboardToRemote(key('r', { ctrlKey: true }), false, state(), defaults)).toBeUndefined();
    expect(
      keyboardToRemote(key('Y', { shiftKey: true }), false, state(), defaults),
    ).toBeUndefined();
  });

  it('ボタンにフォーカスがあるときの Enter と Space はボタンに使う', () => {
    expect(keyboardToRemote(key('Enter'), true, state(), defaults)).toBeUndefined();
    expect(keyboardToRemote(key('ArrowUp'), true, state(), defaults)).toBe(RemoteKey.Up);
    const space = resolveBindings({ dataEnter: ['space'] });
    expect(keyboardToRemote(key(' '), false, state(), space)).toBe(RemoteKey.Enter);
    expect(keyboardToRemote(key(' '), true, state(), space)).toBeUndefined();
  });

  it('文書が使わないキーは渡さない', () => {
    const numeric = state({ usedKeys: new Set(['numeric-tuning']) });
    expect(keyboardToRemote(key('1'), false, state(), defaults)).toBeUndefined();
    expect(keyboardToRemote(key('1'), false, numeric, defaults)).toBe(digitKey(1));
  });

  it('押し続けたキーも渡す', () => {
    expect(keyboardToRemote({ ...key('ArrowDown'), repeat: true }, false, state(), defaults)).toBe(
      RemoteKey.Down,
    );
  });

  it('変えたキーを使い、外したキーは渡さない（プレイヤーの操作に使う）', () => {
    const bindings = resolveBindings({ dataBlue: ['q'], dataLeft: [], data10: ['shift+a'] });
    const numeric = state({ usedKeys: new Set(['numeric-tuning']) });
    expect(keyboardToRemote(key('q'), false, state(), bindings)).toBe(RemoteKey.Blue);
    expect(keyboardToRemote(key('b'), false, state(), bindings)).toBeUndefined();
    expect(keyboardToRemote(key('ArrowLeft'), false, state(), bindings)).toBeUndefined();
    expect(keyboardToRemote(key('A', { shiftKey: true }), false, numeric, bindings)).toBe(
      digitKey(10),
    );
  });
});

describe('remoteKeyCommand', () => {
  it('リモコンのキーに当たる操作。d にはない', () => {
    expect(remoteKeyCommand(RemoteKey.Back)).toBe('dataBack');
    expect(remoteKeyCommand(digitKey(12))).toBe('data12');
    expect(remoteKeyCommand(RemoteKey.Data)).toBeUndefined();
  });
});

describe('dataButtonAction', () => {
  it('出していなければ出す', () => {
    expect(dataButtonAction(undefined)).toBe('open');
  });

  it('出ているとき・読み込みを待っているときは閉じる', () => {
    expect(dataButtonAction(state())).toBe('close');
    expect(dataButtonAction(state({ loaded: false, visible: false }))).toBe('close');
  });

  it('開いているのに隠れていれば、文書に d を送る', () => {
    expect(dataButtonAction(state({ visible: false }))).toBe('press');
  });
});
