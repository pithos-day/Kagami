import { describe, expect, it } from 'vitest';
import { livePreviewUrl, recordedPreviewStep, recordedPreviewUrl } from './preview.ts';

describe('recordedPreviewUrl', () => {
  it('録画の長さに合わせて位置を丸める', () => {
    expect(recordedPreviewStep(60)).toBe(2);
    expect(recordedPreviewStep(3600)).toBe(12);
    expect(recordedPreviewUrl(5, 125.7, 3600)).toBe('/api/play/preview/recorded/5?position=120');
    expect(recordedPreviewUrl(5, 3.9, 60)).toBe('/api/play/preview/recorded/5?position=2');
  });
});

describe('livePreviewUrl', () => {
  const live = { channelId: 101, quality: '1080p', audio: 'main' as const };
  const received = [{ from: 10_500, to: 20_000 }];

  it('見た区間の中なら、2 秒ごとに丸めた時刻にする', () => {
    expect(livePreviewUrl(live, received, 15_300)).toBe(
      '/api/play/preview/live/101?at=14000&quality=1080p&audio=main',
    );
  });

  it('丸めると区間の外に出るときは丸めない', () => {
    expect(livePreviewUrl(live, received, 11_200)).toBe(
      '/api/play/preview/live/101?at=11200&quality=1080p&audio=main',
    );
  });

  it('見ていない時刻は画像がない', () => {
    expect(livePreviewUrl(live, received, 25_000)).toBeUndefined();
    expect(livePreviewUrl(live, [], 15_000)).toBeUndefined();
  });
});
