import { describe, expect, it } from 'vitest';
import { wallStep } from './wallStep.ts';

describe('wallStep', () => {
  const last = 1_000_000;

  it('最初はコメントを出し直す', () => {
    expect(wallStep(undefined, last)).toBe('start');
  });

  it('進んだら、その間のコメントを出す', () => {
    expect(wallStep(last, last + 16)).toBe('advance');
    expect(wallStep(last, last)).toBe('advance');
  });

  it('ライブで放送時刻が少し戻っても、シークとみなさない', () => {
    // hls.js がフラグメントの位置を直したときに、実際に 11ms 戻った
    expect(wallStep(last, last - 11)).toBe('hold');
    expect(wallStep(last, last - 1000)).toBe('hold');
  });

  it('10 秒戻る・進むなどのシークでは出し直す', () => {
    expect(wallStep(last, last - 10_000)).toBe('start');
    expect(wallStep(last, last + 10_000)).toBe('start');
  });
});
