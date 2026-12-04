import type Hls from 'hls.js';
import { useEffect, useRef } from 'react';
import { attachCaptions, type Captions } from './captions.ts';

type Props = {
  src: string;
  /** 録画はプレイリストに終端がなくライブ扱いされるので、先頭から再生させる */
  fromStart?: boolean;
  /** ARIB 字幕を描画する（undefined なら字幕の仕組み自体を読み込まない） */
  captions?: boolean;
  onTimeUpdate?: (currentTime: number) => void;
  /** 音を消して再生する（音ありの自動再生はブラウザに止められる） */
  muted?: boolean;
  /** 再生の準備ができたら video と hls.js（ネイティブ再生なら undefined）を渡す。終わったら undefined */
  onMedia?: (media: Media | undefined) => void;
};

export type Media = {
  video: HTMLVideoElement;
  hls: Hls | undefined;
  /** 音を出している要素。副音声を別のファイルで鳴らしているときだけ video と別になる */
  sound?: HTMLMediaElement;
};

/** hls.js が使えればそれで、使えなければ（iOS Safari など）video 要素のネイティブ再生で HLS を流す */
export const HlsVideo = ({
  src,
  fromStart = false,
  captions,
  onTimeUpdate,
  muted = false,
  onMedia,
}: Props) => {
  const ref = useRef<HTMLVideoElement>(null);
  const onMediaRef = useRef(onMedia);
  onMediaRef.current = onMedia;
  const captionsRef = useRef<Captions>(undefined);
  const hasCaptions = captions !== undefined;
  const captionsVisible = captions ?? false;
  const captionsVisibleRef = useRef(captionsVisible);

  useEffect(() => {
    const video = ref.current;
    if (!video) return;

    let destroy: (() => void) | undefined;
    let cancelled = false;

    if (hasCaptions) {
      void attachCaptions(video).then((attached) => {
        if (cancelled) {
          attached.destroy();
          return;
        }
        attached.setVisible(captionsVisibleRef.current);
        captionsRef.current = attached;
      });
    }

    // hls.js は大きいので、再生するときだけ読み込む
    void import('hls.js').then(({ default: Hls }) => {
      if (cancelled) return;
      if (!Hls.isSupported()) {
        video.src = src;
        void video.play().catch(() => {});
        onMediaRef.current?.({ video, hls: undefined });
        destroy = () => {
          onMediaRef.current?.(undefined);
          video.removeAttribute('src');
          video.load();
        };
        return;
      }
      // ライブは巻き戻せる区間が長くなるので、再生位置より前のバッファは 2 分だけ持つ
      const hls = new Hls(fromStart ? { startPosition: 0 } : { backBufferLength: 120 });
      hls.loadSource(src);
      hls.attachMedia(video);
      hls.on(Hls.Events.MANIFEST_PARSED, () => {
        void video.play().catch(() => {});
      });
      onMediaRef.current?.({ video, hls });
      destroy = () => {
        onMediaRef.current?.(undefined);
        hls.destroy();
      };
    });

    return () => {
      cancelled = true;
      destroy?.();
      captionsRef.current?.destroy();
      captionsRef.current = undefined;
    };
  }, [src, fromStart, hasCaptions]);

  // React は muted を属性に反映しないので、要素に直接設定する（再生前に効いている必要がある）
  useEffect(() => {
    if (ref.current) ref.current.muted = muted;
  }, [muted]);

  // 表示の切り替えでは再生をやり直さない
  useEffect(() => {
    captionsVisibleRef.current = captionsVisible;
    captionsRef.current?.setVisible(captionsVisible);
  }, [captionsVisible]);

  return (
    <video
      ref={ref}
      className="player-video"
      // 操作部は自前（PlayerControls）。標準の操作部は字幕・全画面が二重になるので出さない
      controls={false}
      muted={muted}
      playsInline
      autoPlay
      onTimeUpdate={(e) => onTimeUpdate?.(e.currentTarget.currentTime)}
    >
      {/* ARIB 字幕は aribb24.js が canvas に描くので、track は空 */}
      <track kind="captions" />
    </video>
  );
};
