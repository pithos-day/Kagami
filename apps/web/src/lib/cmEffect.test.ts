import { describe, expect, it } from 'vitest';
import {
  cmFactors,
  cmSkipTarget,
  createCmAutoSkip,
  isInCm,
  parseCmEffect,
  ScaledVolume,
} from './cmEffect.ts';

describe('parseCmEffect', () => {
  it('保存されていなければ、既定（音量 30 %・明るさ 70 %）', () => {
    expect(parseCmEffect(null)).toEqual({ volume: 30, brightness: 70 });
  });

  it('範囲の外は 0〜100 に収め、壊れた項目は既定にする', () => {
    expect(parseCmEffect('{"volume":-5,"brightness":30.4}')).toEqual({ volume: 0, brightness: 30 });
    expect(parseCmEffect('{"volume":250,"brightness":"x"}')).toEqual({
      volume: 100,
      brightness: 70,
    });
    expect(parseCmEffect('[1]')).toEqual({ volume: 30, brightness: 70 });
    expect(parseCmEffect('{')).toEqual({ volume: 30, brightness: 70 });
  });
});

describe('isInCm', () => {
  const cm = [{ from: 10, to: 25 }];
  it('始まりは CM、終わりちょうどは CM の外', () => {
    expect(isInCm(cm, 10)).toBe(true);
    expect(isInCm(cm, 24.9)).toBe(true);
    expect(isInCm(cm, 25)).toBe(false);
    expect(isInCm(cm, 9.9)).toBe(false);
  });
  it('区間か位置がなければ CM の外', () => {
    expect(isInCm(undefined, 12)).toBe(false);
    expect(isInCm(cm, undefined)).toBe(false);
  });
});

describe('cmFactors', () => {
  it('CM の間だけ設定の割合にする', () => {
    expect(cmFactors({ volume: 20, brightness: 50 }, true)).toEqual({
      volume: 0.2,
      brightness: 0.5,
    });
    expect(cmFactors({ volume: 20, brightness: 50 }, false)).toEqual({ volume: 1, brightness: 1 });
  });
});

describe('ScaledVolume', () => {
  it('CM の間だけ下げ、終われば元の音量に戻す', () => {
    const el = { volume: 0.8 };
    const v = new ScaledVolume(el);
    v.setFactor(0.25);
    expect(el.volume).toBeCloseTo(0.2);
    expect(v.userVolume).toBe(0.8);
    v.setFactor(1);
    expect(el.volume).toBe(0.8);
  });

  it('CM の間に音量を変えたら、CM が終わったときその音量になる', () => {
    const el = { volume: 0.8 };
    const v = new ScaledVolume(el);
    v.setFactor(0.5);
    v.setUserVolume(0.4);
    expect(el.volume).toBeCloseTo(0.2);
    expect(v.userVolume).toBe(0.4);
    v.setFactor(1);
    expect(el.volume).toBe(0.4);
  });

  it('0 % なら音を消し、CM の外でほかから変えた音量を拾う', () => {
    const el = { volume: 0.8 };
    const v = new ScaledVolume(el);
    el.volume = 0.6;
    v.setFactor(0);
    expect(el.volume).toBe(0);
    expect(v.userVolume).toBe(0.6);
    v.setFactor(1);
    expect(el.volume).toBe(0.6);
  });
});

describe('cmSkipTarget', () => {
  const cm = [
    { from: 10, to: 25 },
    { from: 40, to: 70 },
  ];
  it('CM の中なら、その CM の終わり', () => {
    expect(cmSkipTarget(cm, 10, { minRemaining: 2 })).toBe(25);
    expect(cmSkipTarget(cm, 50, { minRemaining: 2 })).toBe(70);
  });
  it('CM の外か、位置が分からなければ出さない', () => {
    expect(cmSkipTarget(cm, 30, { minRemaining: 2 })).toBeUndefined();
    expect(cmSkipTarget(cm, 25, { minRemaining: 2 })).toBeUndefined();
    expect(cmSkipTarget(cm, undefined, { minRemaining: 2 })).toBeUndefined();
    expect(cmSkipTarget(undefined, 12, { minRemaining: 2 })).toBeUndefined();
  });
  it('終わりが目の前なら出さない', () => {
    expect(cmSkipTarget(cm, 23.5, { minRemaining: 2 })).toBeUndefined();
    expect(cmSkipTarget(cm, 23, { minRemaining: 2 })).toBe(25);
  });
  it('終わりがまだ再生できない先なら出さない', () => {
    expect(cmSkipTarget(cm, 50, { minRemaining: 2, reachableEnd: 60 })).toBeUndefined();
    expect(cmSkipTarget(cm, 50, { minRemaining: 2, reachableEnd: 70 })).toBe(70);
  });
});

describe('createCmAutoSkip', () => {
  it('行き先があれば飛び、同じ CM は 2 回目から飛ばない', () => {
    const next = createCmAutoSkip();
    expect(next(25)).toBe(25);
    expect(next(25)).toBeUndefined();
    expect(next(70)).toBe(70);
  });
  it('行き先がなければ飛ばない（あとで行き先ができれば飛ぶ）', () => {
    const next = createCmAutoSkip();
    expect(next(undefined)).toBeUndefined();
    expect(next(25)).toBe(25);
  });
});
