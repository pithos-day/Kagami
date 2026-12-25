import { useEffect } from 'react';

/** 副音声と映像の再生位置がこれ以上ずれたら合わせ直す（秒） */
const SUB_AUDIO_DRIFT = 0.3;

/** 副音声の audio を video の再生・一時停止・シーク・速度に合わせる */
export const useSyncedAudio = (video: HTMLVideoElement | null, audio: HTMLAudioElement | null) => {
  useEffect(() => {
    if (!video || !audio) return;
    const align = () => {
      if (Math.abs(audio.currentTime - video.currentTime) > SUB_AUDIO_DRIFT) {
        audio.currentTime = video.currentTime;
      }
    };
    const play = () => {
      align();
      void audio.play().catch(() => {});
    };
    const pause = () => audio.pause();
    const rate = () => {
      audio.playbackRate = video.playbackRate;
    };
    const handlers: [string, () => void][] = [
      ['play', play],
      ['playing', play],
      ['pause', pause],
      ['waiting', pause],
      ['seeked', align],
      ['timeupdate', align],
      ['ratechange', rate],
    ];
    for (const [name, handler] of handlers) video.addEventListener(name, handler);
    rate();
    if (!video.paused) play();
    return () => {
      for (const [name, handler] of handlers) video.removeEventListener(name, handler);
      audio.pause();
    };
  }, [video, audio]);
};

/**
 * 副音声（sub）があれば映像の音を消してそちらを鳴らし、なければ映像の音を鳴らす。
 * 音量を自分で持たない TV の画面と、リモコンの手元の映像で使う（プレイヤーは音量とミュートを引き継いで切り替える）
 */
export const useSubAudio = (
  video: HTMLVideoElement | null,
  sub: HTMLAudioElement | null,
  muted: boolean,
) => {
  useSyncedAudio(video, sub);
  useEffect(() => {
    // React は muted を属性に反映しないので、要素に直接設定する
    if (video) video.muted = muted || sub !== null;
    if (!sub) return;
    sub.muted = muted;
    // 前に再生を止められていても、音を出す操作をしたときに鳴らし始める
    if (video && !video.paused) void sub.play().catch(() => {});
  }, [video, sub, muted]);
};
