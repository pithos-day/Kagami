import { describe, expect, it } from 'vitest';
import { isExperimentalShown } from './experimental.ts';

describe('isExperimentalShown', () => {
  it('管理者が有効にし、ユーザーが表示すると選んだときだけ出す', () => {
    expect(isExperimentalShown(true, true)).toBe(true);
    expect(isExperimentalShown(true, false)).toBe(false);
    expect(isExperimentalShown(false, true)).toBe(false);
    expect(isExperimentalShown(false, false)).toBe(false);
  });

  it('アプリの設定がまだ読めていないときは出さない', () => {
    expect(isExperimentalShown(undefined, true)).toBe(false);
  });
});
