import { describe, expect, it } from 'vitest';
import {
  experimentalShowBlocked,
  hasExperimentalFeatures,
  isExperimentalShown,
} from './experimental.ts';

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

describe('experimentalShowBlocked', () => {
  it('管理者が有効にしていないときは、見る人に合わせた理由を返す', () => {
    expect(experimentalShowBlocked(false, true)).toBe('admin');
    expect(experimentalShowBlocked(false, false)).toBe('user');
  });

  it('有効なとき、まだ読めていないときは止めない', () => {
    expect(experimentalShowBlocked(true, false)).toBeUndefined();
    expect(experimentalShowBlocked(undefined, false)).toBeUndefined();
  });
});

describe('hasExperimentalFeatures', () => {
  it('試験的な機能が 1 つもないときは設定のページを出さない', () => {
    expect(hasExperimentalFeatures([])).toBe(false);
  });

  it('試験的な機能があるときは設定のページを出す', () => {
    expect(hasExperimentalFeatures(['thumbnail'])).toBe(true);
  });
});
