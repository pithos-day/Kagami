import { describe, expect, it } from 'vitest';
import { formatBytes, formatClockDuration, formatDuration } from './format.ts';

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
