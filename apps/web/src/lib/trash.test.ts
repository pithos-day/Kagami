import { describe, expect, it } from 'vitest';
import { formatPurgeRemaining } from './trash.ts';

const HOUR = 60 * 60 * 1000;
const DAY = 24 * HOUR;

describe('formatPurgeRemaining', () => {
  it('1 日以上は日数を切り上げて出す', () => {
    expect(formatPurgeRemaining(7 * DAY, 0)).toBe('あと 7 日で削除');
    expect(formatPurgeRemaining(6 * DAY + 1, 0)).toBe('あと 7 日で削除');
    expect(formatPurgeRemaining(DAY, 0)).toBe('あと 1 日で削除');
  });

  it('1 日を切ったら時間で出す', () => {
    expect(formatPurgeRemaining(DAY - 1, 0)).toBe('あと 24 時間で削除');
    expect(formatPurgeRemaining(1, 0)).toBe('あと 1 時間で削除');
  });

  it('期限を過ぎたら、まもなく削除', () => {
    expect(formatPurgeRemaining(0, 0)).toBe('まもなく削除');
    expect(formatPurgeRemaining(0, HOUR)).toBe('まもなく削除');
  });
});
