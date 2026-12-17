import { describe, expect, it } from 'vitest';
import { clamp, clamp01 } from './clamp.ts';

describe('clamp', () => {
  it('範囲の中ならそのまま返す', () => {
    expect(clamp(0.4, 0, 1)).toBe(0.4);
  });

  it('範囲の外なら端に収める', () => {
    expect(clamp(-3, 0, 1)).toBe(0);
    expect(clamp(7, 0, 1)).toBe(1);
  });

  it('min が max より大きければ min を返す', () => {
    expect(clamp(5, 10, 3)).toBe(10);
  });
});

describe('clamp01', () => {
  it('0〜1 に収める', () => {
    expect(clamp01(-0.2)).toBe(0);
    expect(clamp01(0.3)).toBe(0.3);
    expect(clamp01(1.7)).toBe(1);
  });
});
