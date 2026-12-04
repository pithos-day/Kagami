import { describe, expect, it } from 'vitest';
import { resumePosition } from './watchProgress.ts';

describe('resumePosition', () => {
  it('途中まで見ていれば続きから', () => {
    expect(resumePosition(600, 1800)).toBe(600);
    expect(resumePosition(600, undefined)).toBe(600);
  });

  it('見始めたばかりか、ほぼ見終わっていれば最初から', () => {
    expect(resumePosition(undefined, 1800)).toBe(0);
    expect(resumePosition(5, 1800)).toBe(0);
    expect(resumePosition(1770, 1800)).toBe(0);
  });
});
