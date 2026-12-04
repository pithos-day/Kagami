import { describe, expect, it } from 'vitest';
import { commentHeatmap } from './heatmap.ts';

describe('commentHeatmap', () => {
  it('コメントの多いところが 1 になり、範囲外は数えない', () => {
    const start = 1_000_000;
    const comments = [
      ...Array.from({ length: 10 }, () => ({ at: start + 75_000 })), // 75 秒（4 つ目の区切り）
      { at: start + 5_000 },
      { at: start - 1 },
      { at: start + 100_000 },
    ];
    const map = commentHeatmap(comments, start, 100, 4);
    expect(map).toHaveLength(4);
    expect(Math.max(...(map ?? []))).toBe(1);
    expect(map?.[3]).toBe(1);
    expect(map?.[0]).toBeLessThan(map?.[3] ?? 0);
  });

  it('コメントがないか長さが分からなければ出さない', () => {
    expect(commentHeatmap([], 0, 100)).toBeUndefined();
    expect(commentHeatmap([{ at: 1 }], 0, 0)).toBeUndefined();
  });
});
