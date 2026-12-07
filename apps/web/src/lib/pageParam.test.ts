import { describe, expect, it } from 'vitest';
import { pageFromParams, withPage } from './pageParam.ts';

describe('pageFromParams', () => {
  it('?page= は 1 から数え、0 から数えた番号を返す', () => {
    expect(pageFromParams(new URLSearchParams('page=3'))).toBe(2);
    expect(pageFromParams(new URLSearchParams('page=1'))).toBe(0);
  });

  it('無いときや数でないときは 1 ページ目', () => {
    for (const q of ['', 'page=', 'page=abc', 'page=0', 'page=-2', 'page=1.5']) {
      expect(pageFromParams(new URLSearchParams(q))).toBe(0);
    }
  });
});

describe('withPage', () => {
  it('ほかのパラメーターを残してページだけ変える', () => {
    expect(withPage(new URLSearchParams('q=abc'), 2).toString()).toBe('q=abc&page=3');
  });

  it('1 ページ目は ?page= を消す', () => {
    expect(withPage(new URLSearchParams('q=abc&page=3'), 0).toString()).toBe('q=abc');
  });

  it('元の params を変えない', () => {
    const params = new URLSearchParams('page=2');
    withPage(params, 4);
    expect(params.toString()).toBe('page=2');
  });
});
