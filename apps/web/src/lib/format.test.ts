import { describe, expect, it } from 'vitest';
import { formatBytes, formatDuration } from './format.ts';

describe('formatBytes', () => {
  it('単位を選んで表示する', () => {
    expect(formatBytes(512)).toBe('512 B');
    expect(formatBytes(1536)).toBe('1.5 KB');
    expect(formatBytes(5789396080)).toBe('5.4 GB');
    expect(formatBytes(5325081346048)).toBe('4.8 TB');
    expect(formatBytes(150 * 1024 * 1024)).toBe('150 MB');
  });
});

describe('formatDuration', () => {
  it('時間と分で表示する', () => {
    expect(formatDuration(30 * 60000)).toBe('30分');
    expect(formatDuration(60 * 60000)).toBe('1時間');
    expect(formatDuration(90 * 60000)).toBe('1時間30分');
  });
});
