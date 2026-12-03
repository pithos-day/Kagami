import { useEffect, useRef } from 'react';

type Props = {
  src: string;
  onTimeUpdate?: (currentTime: number) => void;
};

/** hls.js が使えればそれで、使えなければ（iOS Safari など）video 要素のネイティブ再生で HLS を流す */
export const HlsVideo = ({ src, onTimeUpdate }: Props) => {
  const ref = useRef<HTMLVideoElement>(null);

  useEffect(() => {
    const video = ref.current;
    if (!video) return;

    let destroy: (() => void) | undefined;
    let cancelled = false;

    // hls.js は大きいので、再生するときだけ読み込む
    void import('hls.js').then(({ default: Hls }) => {
      if (cancelled) return;
      if (!Hls.isSupported()) {
        video.src = src;
        void video.play().catch(() => {});
        destroy = () => {
          video.removeAttribute('src');
          video.load();
        };
        return;
      }
      const hls = new Hls();
      hls.loadSource(src);
      hls.attachMedia(video);
      hls.on(Hls.Events.MANIFEST_PARSED, () => {
        void video.play().catch(() => {});
      });
      destroy = () => hls.destroy();
    });

    return () => {
      cancelled = true;
      destroy?.();
    };
  }, [src]);

  return (
    <video
      ref={ref}
      className="player-video"
      controls
      playsInline
      autoPlay
      onTimeUpdate={(e) => onTimeUpdate?.(e.currentTarget.currentTime)}
    >
      {/* ARIB 字幕は未対応（transcoder で対応する） */}
      <track kind="captions" />
    </video>
  );
};
