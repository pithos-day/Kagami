import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { audioGapSkipTarget, type StallFragment, watchStall } from './stall.ts';

const av = { audio: {}, video: {} };
const videoOnly = { video: {} };
const notLoaded = {};
const frag = (start: number, elementaryStreams: StallFragment['elementaryStreams']) => ({
  start,
  duration: 0.5,
  elementaryStreams,
});

describe('audioGapSkipTarget', () => {
  // 実際に止まったときのセグメント（受信し直した直後に音声が数秒抜けた）
  const fragments = [
    frag(0, av),
    frag(0.5, av), // 途中で音声が切れている
    frag(1, videoOnly),
    frag(1.5, notLoaded),
    frag(2, notLoaded),
  ];

  it('音声が途中で切れたセグメントで止まったら、映像だけのセグメントを飛ばす', () => {
    expect(audioGapSkipTarget(0.6, fragments)).toBe(1.5);
  });

  it('飛ばした先も映像だけなら、また次へ進む', () => {
    const loaded = fragments.map((f) => (f.start === 1.5 ? frag(1.5, videoOnly) : f));
    expect(audioGapSkipTarget(1.5, loaded)).toBe(2);
  });

  it('音声の抜けがなければ飛ばさない（通信が遅いだけなら hls.js に任せる）', () => {
    expect(audioGapSkipTarget(0.6, [frag(0, av), frag(0.5, av), frag(1, notLoaded)])).toBe(
      undefined,
    );
  });

  it('音声のない配信では飛ばさない', () => {
    expect(audioGapSkipTarget(0.2, [frag(0, videoOnly), frag(0.5, videoOnly)])).toBe(undefined);
  });

  it('抜けの先にセグメントがまだなければ飛ばさない', () => {
    expect(audioGapSkipTarget(0.6, [frag(0, av), frag(0.5, av), frag(1, videoOnly)])).toBe(
      undefined,
    );
  });
});

describe('watchStall', () => {
  beforeEach(() => vi.useFakeTimers());
  afterEach(() => vi.useRealTimers());

  const fakeVideo = () =>
    ({ currentTime: 0.6, paused: false, ended: false, seeking: false }) as HTMLVideoElement;

  it('音声の抜けで止まったら先へ進め、進まなければ止まったと知らせる', () => {
    const video = fakeVideo();
    const onStallChange = vi.fn();
    const stop = watchStall({
      video,
      fragments: () => [frag(0, av), frag(0.5, av), frag(1, videoOnly), frag(1.5, notLoaded)],
      onStallChange,
      now: () => Date.now(),
    });
    vi.advanceTimersByTime(1000);
    expect(video.currentTime).toBe(0.6);
    vi.advanceTimersByTime(1000);
    expect(video.currentTime).toBe(1.5);
    // 飛ばした先でも進まない（飛ばせる抜けもない）
    vi.advanceTimersByTime(4500);
    expect(onStallChange).not.toHaveBeenCalled();
    vi.advanceTimersByTime(1000);
    expect(onStallChange).toHaveBeenLastCalledWith(true);
    video.currentTime = 1.6;
    vi.advanceTimersByTime(500);
    expect(onStallChange).toHaveBeenLastCalledWith(false);
    stop();
  });

  it('一時停止中は止まったと言わない', () => {
    const video = { ...fakeVideo(), paused: true } as HTMLVideoElement;
    const onStallChange = vi.fn();
    const stop = watchStall({ video, fragments: () => [], onStallChange, now: () => Date.now() });
    vi.advanceTimersByTime(10_000);
    expect(onStallChange).not.toHaveBeenCalled();
    stop();
  });
});
