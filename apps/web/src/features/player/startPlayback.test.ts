import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { LIVE_WAIT_MAX_MS, playWhenDelayed, startPlayback } from './startPlayback.ts';

// node には HTMLMediaElement がないので、使う定数だけ用意する
vi.stubGlobal('HTMLMediaElement', { HAVE_FUTURE_DATA: 3 });

/** 再生位置・シークできる範囲・再生の成否を自由に決められる video */
const fakeVideo = () => {
  const target = new EventTarget();
  const state = {
    currentTime: 0,
    readyState: 4,
    muted: false,
    paused: true,
    end: 0,
    /** play() を断る回数（音ありの自動再生を止められたとき） */
    blocked: 0,
    plays: 0,
  };
  const video = {
    get currentTime() {
      return state.currentTime;
    },
    get readyState() {
      return state.readyState;
    },
    get duration() {
      return state.end;
    },
    get muted() {
      return state.muted;
    },
    set muted(value: boolean) {
      state.muted = value;
    },
    get paused() {
      return state.paused;
    },
    seekable: {
      get length() {
        return 1;
      },
      end: () => state.end,
    },
    play: () => {
      state.plays++;
      if (state.blocked > 0 && !state.muted) {
        state.blocked--;
        return Promise.reject(new DOMException('blocked', 'NotAllowedError'));
      }
      state.paused = false;
      target.dispatchEvent(new Event('play'));
      return Promise.resolve();
    },
    pause: () => {
      state.paused = true;
    },
    addEventListener: target.addEventListener.bind(target),
    removeEventListener: target.removeEventListener.bind(target),
  };
  return { video: video as unknown as HTMLVideoElement, state };
};

describe('startPlayback', () => {
  it('音ありの自動再生を止められたら、音を消して再生し、知らせる', async () => {
    const { video, state } = fakeVideo();
    state.blocked = 1;
    const onBlocked = vi.fn();
    await startPlayback(video, onBlocked);
    expect(state).toMatchObject({ muted: true, paused: false });
    expect(onBlocked).toHaveBeenCalledTimes(1);
  });

  it('onBlocked がなければ、止められても音は消さない', async () => {
    const { video, state } = fakeVideo();
    state.blocked = 1;
    await startPlayback(video);
    expect(state).toMatchObject({ muted: false, paused: true });
  });
});

describe('playWhenDelayed', () => {
  beforeEach(() => {
    vi.useFakeTimers();
  });
  afterEach(() => {
    vi.useRealTimers();
  });

  it('録画などは待たずに再生する', () => {
    const { video, state } = fakeVideo();
    const onWaiting = vi.fn();
    playWhenDelayed(video, { live: false, onWaiting });
    expect(state.paused).toBe(false);
    expect(onWaiting).toHaveBeenCalledWith(false);
  });

  it('ライブは最新から 3 秒遅れるまで待ってから再生する', () => {
    const { video, state } = fakeVideo();
    state.end = 1;
    const onWaiting = vi.fn();
    playWhenDelayed(video, { live: true, onWaiting });
    expect(onWaiting).toHaveBeenLastCalledWith(true);
    vi.advanceTimersByTime(1000);
    expect(state.paused).toBe(true);
    state.end = 3;
    vi.advanceTimersByTime(200);
    expect(state.paused).toBe(false);
    expect(onWaiting).toHaveBeenLastCalledWith(false);
  });

  it('待っているあいだにほかの所が再生させても、止め直して待ち続ける', () => {
    const { video, state } = fakeVideo();
    state.end = 1;
    const onWaiting = vi.fn();
    playWhenDelayed(video, { live: true, onWaiting });
    // TV の画面やリモコンの「再生」が呼ぶ
    void video.play();
    expect(state.paused).toBe(true);
    vi.advanceTimersByTime(1000);
    expect(onWaiting).toHaveBeenLastCalledWith(true);
    state.end = 3;
    vi.advanceTimersByTime(200);
    expect(state.paused).toBe(false);
    expect(onWaiting).toHaveBeenLastCalledWith(false);
    // 再生を始めたあとは止め直さない
    video.pause();
    void video.play();
    expect(state.paused).toBe(false);
  });

  it('待ち始める前に再生させられていたら、止めてから待つ', () => {
    const { video, state } = fakeVideo();
    state.end = 1;
    void video.play();
    const onWaiting = vi.fn();
    playWhenDelayed(video, { live: true, onWaiting });
    expect(state.paused).toBe(true);
    expect(onWaiting).toHaveBeenLastCalledWith(true);
    state.end = 3;
    vi.advanceTimersByTime(200);
    expect(state.paused).toBe(false);
  });

  it('遅れがたまらないまま待ちすぎたら、再生を始める', () => {
    const { video, state } = fakeVideo();
    state.end = 1;
    // 開始位置がバッファの穴に入っていて、データが読めない
    state.readyState = 1;
    const onWaiting = vi.fn();
    playWhenDelayed(video, { live: true, onWaiting });
    vi.advanceTimersByTime(LIVE_WAIT_MAX_MS - 400);
    expect(state.paused).toBe(true);
    vi.advanceTimersByTime(600);
    expect(state.paused).toBe(false);
    expect(onWaiting).toHaveBeenLastCalledWith(false);
  });

  it('止めたあとは再生を始めない', () => {
    const { video, state } = fakeVideo();
    state.end = 1;
    const stop = playWhenDelayed(video, { live: true, onWaiting: vi.fn() });
    stop();
    state.end = 10;
    vi.advanceTimersByTime(1000);
    expect(state.paused).toBe(true);
  });
});
