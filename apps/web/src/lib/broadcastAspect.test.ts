import { describe, expect, it } from 'vitest';
import { fillsWideFrame } from './broadcastAspect.ts';

describe('fillsWideFrame', () => {
  it('画素の比が使われていない 1440×1080 の放送は、16:9 に引き伸ばす', () => {
    expect(fillsWideFrame(1440, 1080)).toBe(true);
  });

  it('16:9 の映像は、画面いっぱいに出す', () => {
    expect(fillsWideFrame(1920, 1080)).toBe(true);
    expect(fillsWideFrame(1280, 720)).toBe(true);
  });

  it('4:3 の SD は引き伸ばさない', () => {
    expect(fillsWideFrame(640, 480)).toBe(false);
    expect(fillsWideFrame(720, 480)).toBe(false);
  });

  it('大きさが分からないうちは引き伸ばさない', () => {
    expect(fillsWideFrame(0, 0)).toBe(false);
  });
});
