import { describe, expect, it } from 'vitest';
import { formatBytes, formatClockDuration, formatCompactCount, formatDuration } from './format.ts';

describe('formatBytes', () => {
  it('単位を選んで表示する', () => {
    expect(formatBytes(512)).toBe('512 B');
    expect(formatBytes(1500)).toBe('1.5 KB');
    expect(formatBytes(5_400_000_000)).toBe('5.4 GB');
    expect(formatBytes(4_800_000_000_000)).toBe('4.8 TB');
    expect(formatBytes(150_000_000)).toBe('150 MB');
    // 容量の上限の入力（1 GB = 1000^3）と表示がそろう
    expect(formatBytes(100 * 1000 ** 3)).toBe('100 GB');
  });
});

describe('formatDuration', () => {
  it('時間と分で表示する', () => {
    expect(formatDuration(30 * 60000)).toBe('30分');
    expect(formatDuration(60 * 60000)).toBe('1時間');
    expect(formatDuration(90 * 60000)).toBe('1時間30分');
  });
});

describe('formatClockDuration', () => {
  it('1 時間未満は分:秒、以上は時:分:秒', () => {
    expect(formatClockDuration(65)).toBe('1:05');
    expect(formatClockDuration(3723.9)).toBe('1:02:03');
  });
});

describe('formatCompactCount', () => {
  it('1 万未満はそのまま、1 万以上は万で縮める', () => {
    expect(formatCompactCount(0)).toBe('0');
    expect(formatCompactCount(9999)).toBe('9,999');
    expect(formatCompactCount(10_000)).toBe('1万');
    expect(formatCompactCount(10_340)).toBe('1万');
    expect(formatCompactCount(12_345)).toBe('1.2万');
    expect(formatCompactCount(1_234_567)).toBe('123.4万');
  });

  it('切り捨てて、実際より多く見せない', () => {
    expect(formatCompactCount(99_999)).toBe('9.9万');
    expect(formatCompactCount(999_999)).toBe('99.9万');
  });
});
