import { describe, expect, it } from 'vitest';
import { buildCmSettings, parseCmSetting } from './cmSettings.ts';

describe('parseCmSetting', () => {
  it('範囲の中の整数だけを受け付ける', () => {
    expect(parseCmSetting('harvestThreads', '2')).toBe(2);
    expect(parseCmSetting('harvestParallel', '0')).toBe(0);
    expect(parseCmSetting('harvestThreads', '0')).toBeUndefined();
    expect(parseCmSetting('harvestThreads', '9')).toBeUndefined();
    expect(parseCmSetting('minPrograms', '1.5')).toBeUndefined();
    expect(parseCmSetting('minPrograms', '')).toBeUndefined();
    expect(parseCmSetting('minPrograms', '-1')).toBeUndefined();
  });
});

describe('buildCmSettings', () => {
  it('正しければ保存する設定を作る', () => {
    expect(
      buildCmSettings(false, { minPrograms: '2', harvestParallel: '2', harvestThreads: '1' }),
    ).toEqual({
      settings: { useUnjudged: false, minPrograms: 2, harvestParallel: 2, harvestThreads: 1 },
    });
  });

  it('正しくない項目を返す', () => {
    expect(
      buildCmSettings(true, { minPrograms: '0', harvestParallel: '5', harvestThreads: '1' }),
    ).toEqual({ invalid: ['minPrograms', 'harvestParallel'] });
  });
});
