import { describe, expect, it } from 'vitest';
import { cmFactors, isInCm, parseCmEffect, ScaledVolume } from './cmEffect.ts';

describe('parseCmEffect', () => {
  it('保存されていなければ、どちらも 100 %', () => {
    expect(parseCmEffect(null)).toEqual({ volume: 100, brightness: 100 });
  });

  it('範囲の外は 0〜100 に収め、壊れた項目は既定にする', () => {
    expect(parseCmEffect('{"volume":-5,"brightness":30.4}')).toEqual({ volume: 0, brightness: 30 });
    expect(parseCmEffect('{"volume":250,"brightness":"x"}')).toEqual({
      volume: 100,
      brightness: 100,
    });
    expect(parseCmEffect('[1]')).toEqual({ volume: 100, brightness: 100 });
    expect(parseCmEffect('{')).toEqual({ volume: 100, brightness: 100 });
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
