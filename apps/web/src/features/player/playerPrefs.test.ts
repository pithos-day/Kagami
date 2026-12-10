import { describe, expect, it } from 'vitest';
import { settingDefaults } from '../../lib/settingDefaults.ts';
import { clampRate, formatRate, parseScreenshotOverlay } from './playerPrefs.ts';

const DEFAULT_SCREENSHOT_OVERLAY = settingDefaults['kagami.screenshot.overlay'];

describe('parseScreenshotOverlay', () => {
  it('保存がなければすべて重ねる', () => {
    expect(parseScreenshotOverlay(null)).toEqual(DEFAULT_SCREENSHOT_OVERLAY);
  });

  it('保存した値を読み、欠けた項目や壊れた値は既定にする', () => {
    expect(parseScreenshotOverlay('{"comments":false,"clock":"x"}')).toEqual({
      captions: true,
      comments: false,
      clock: true,
    });
    expect(parseScreenshotOverlay('{')).toEqual(DEFAULT_SCREENSHOT_OVERLAY);
    expect(parseScreenshotOverlay('null')).toEqual(DEFAULT_SCREENSHOT_OVERLAY);
  });
});

describe('clampRate', () => {
  it('0.25〜3 倍に収め、0.05 刻みにそろえる', () => {
    expect(clampRate(0.1)).toBe(0.25);
    expect(clampRate(5)).toBe(3);
    expect(clampRate(1.234)).toBe(1.25);
    expect(clampRate(Number.NaN)).toBe(1);
  });
});

describe('formatRate', () => {
  it('余計な 0 を付けない', () => {
    expect(formatRate(1.5)).toBe('1.5');
    expect(formatRate(1.25)).toBe('1.25');
    expect(formatRate(2)).toBe('2');
  });
});
