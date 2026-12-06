import { describe, expect, it } from 'vitest';
import { parsePlayerVolume } from './playerVolume.ts';

describe('parsePlayerVolume', () => {
  it('保存した音量とミュートを読む', () => {
    expect(parsePlayerVolume('{"volume":0.35,"muted":true}')).toEqual({
      volume: 0.35,
      muted: true,
    });
  });

  it('範囲の外の音量は 0〜1 に収める', () => {
    expect(parsePlayerVolume('{"volume":3,"muted":false}')).toEqual({ volume: 1, muted: false });
  });

  it('保存がないか壊れていれば undefined', () => {
    expect(parsePlayerVolume(null)).toBeUndefined();
    expect(parsePlayerVolume('not json')).toBeUndefined();
    expect(parsePlayerVolume('{"muted":true}')).toBeUndefined();
  });
});
