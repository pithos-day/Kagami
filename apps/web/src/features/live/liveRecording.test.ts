import { describe, expect, it } from 'vitest';
import { findLiveRecording } from './liveRecording.ts';

describe('findLiveRecording', () => {
  const now = 10_000;
  const item = {
    channelId: 1,
    startAt: 0,
    endAt: 20_000,
    isRecording: true,
    videoFiles: [
      { id: 7, type: 'encoded' },
      { id: 8, type: 'ts' },
    ],
  };

  it('チャンネルでいま録画している TS のファイル', () => {
    expect(findLiveRecording([item], 1, now)).toBe(8);
  });

  it('ほかのチャンネルや、終わった録画は使わない', () => {
    expect(findLiveRecording([item], 2, now)).toBeUndefined();
    expect(findLiveRecording([{ ...item, isRecording: false }], 1, now)).toBeUndefined();
    expect(findLiveRecording([item], 1, 20_000)).toBeUndefined();
  });
});
