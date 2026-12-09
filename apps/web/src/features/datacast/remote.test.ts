import { describe, expect, it } from 'vitest';
import {
  dataButtonAction,
  digitKey,
  type KeyGroup,
  keyboardToRemote,
  RemoteKey,
  type RemoteState,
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

describe('keyboardToRemote', () => {
  it('見えているあいだは、矢印・Enter・Backspace・色を渡す', () => {
    const s = state();
    expect(keyboardToRemote('ArrowLeft', false, s)).toBe(RemoteKey.Left);
    expect(keyboardToRemote('Enter', false, s)).toBe(RemoteKey.Enter);
    expect(keyboardToRemote('Backspace', false, s)).toBe(RemoteKey.Back);
    expect(keyboardToRemote('g', false, s)).toBe(RemoteKey.Green);
    expect(keyboardToRemote('Y', false, s)).toBe(RemoteKey.Yellow);
  });

  it('隠れている・開いていないときは渡さない（シークなどプレイヤーの操作に使う）', () => {
    expect(keyboardToRemote('ArrowLeft', false, state({ visible: false }))).toBeUndefined();
    expect(keyboardToRemote('ArrowLeft', false, undefined)).toBeUndefined();
  });

  it('プレイヤーのほかのキーと d は渡さない', () => {
    expect(keyboardToRemote('d', false, state())).toBeUndefined();
    expect(keyboardToRemote(' ', false, state())).toBeUndefined();
    expect(keyboardToRemote('m', false, state())).toBeUndefined();
  });

  it('ボタンにフォーカスがあるときの Enter はボタンに使う', () => {
    expect(keyboardToRemote('Enter', true, state())).toBeUndefined();
    expect(keyboardToRemote('ArrowUp', true, state())).toBe(RemoteKey.Up);
  });

  it('文書が使わないキーは渡さない', () => {
    expect(keyboardToRemote('1', false, state())).toBeUndefined();
    expect(keyboardToRemote('1', false, state({ usedKeys: new Set(['numeric-tuning']) }))).toBe(
      digitKey(1),
    );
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
