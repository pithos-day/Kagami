import { describe, expect, it } from 'vitest';
import { clamp } from './clamp.ts';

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
