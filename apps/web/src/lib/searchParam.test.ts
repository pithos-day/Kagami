import { describe, expect, it } from 'vitest';
import { choiceFromParams, withParam } from './searchParam.ts';

const orders = ['frequent', 'recent'] as const;

describe('choiceFromParams', () => {
  it('許した値ならそのまま返す', () => {
    expect(choiceFromParams(new URLSearchParams('order=recent'), 'order', orders, 'frequent')).toBe(
      'recent',
    );
  });

  it('無いときや知らない値のときは fallback', () => {
    for (const q of ['', 'order=', 'order=old', 'order=RECENT']) {
      expect(choiceFromParams(new URLSearchParams(q), 'order', orders, 'frequent')).toBe(
        'frequent',
      );
    }
  });

  it('空文字も許した値に含めれば読める', () => {
    const verdicts = ['', 'cm', 'notCm', 'all'] as const;
    expect(choiceFromParams(new URLSearchParams('verdict=all'), 'verdict', verdicts, '')).toBe(
      'all',
    );
    expect(choiceFromParams(new URLSearchParams('verdict=x'), 'verdict', verdicts, '')).toBe('');
  });
});

describe('withParam', () => {
  it('ほかのパラメーターを残して key だけ変える', () => {
    expect(withParam(new URLSearchParams('a=1&order=recent'), 'order', 'old').toString()).toBe(
      'a=1&order=old',
    );
  });

  it('fallback と同じ値なら消す', () => {
    expect(
      withParam(
        new URLSearchParams('a=1&order=recent'),
        'order',
        'frequent',
        'frequent',
      ).toString(),
    ).toBe('a=1');
    expect(withParam(new URLSearchParams('channel=3'), 'channel', '').toString()).toBe('');
  });

  it('元の params は変えない', () => {
    const params = new URLSearchParams('order=recent');
    withParam(params, 'order', 'frequent', 'frequent');
    expect(params.toString()).toBe('order=recent');
  });
});
