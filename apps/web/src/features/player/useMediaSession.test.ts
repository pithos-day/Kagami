import { describe, expect, it } from 'vitest';
import { validPositionState } from './useMediaSession.ts';

describe('validPositionState', () => {
  it('長さが分からなければ渡さない', () => {
    expect(validPositionState(undefined)).toBeUndefined();
    expect(validPositionState({ position: 1, duration: 0 })).toBeUndefined();
    expect(validPositionState({ position: 1, duration: Number.NaN })).toBeUndefined();
    expect(validPositionState({ position: 1, duration: Number.POSITIVE_INFINITY })).toBeUndefined();
  });

  it('位置は 0〜長さに収める', () => {
    expect(validPositionState({ position: 120, duration: 100 })).toEqual({
      position: 100,
      duration: 100,
    });
    expect(validPositionState({ position: -1, duration: 100 })).toEqual({
      position: 0,
      duration: 100,
    });
  });
});
