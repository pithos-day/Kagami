import type Hls from 'hls.js';
import { useEffect, useRef } from 'react';
import { attachCaptions } from './captions.ts';
import { liveStartPosition } from './liveStart.ts';
import { watchStall } from './stall.ts';
import { useCaptionsLayer } from './useCaptionsLayer.ts';

type Props = {
  src: string;
  /** 録画はプレイリストに終端がなくライブ扱いされるので、先頭から再生させる */
  fromStart?: boolean;
  /** ARIB 字幕を描画する（undefined なら字幕の仕組み自体を読み込まない） */
  captions?: boolean;
  onTimeUpdate?: (currentTime: number) => void;
  /** 音を消して再生する（音ありの自動再生はブラウザに止められる） */
  muted?: boolean;
  /** キャスト（別の機器で再生する）のボタンを映像に重ねない。TV の視聴用ページでは、起動した直後に左上に出てしまう */
  disableRemotePlayback?: boolean;
  /** 再生の準備ができたら video と hls.js（ネイティブ再生なら undefined）を渡す。終わったら undefined */
  onMedia?: (media: Media | undefined) => void;
  /** 再生が進まなくなったとき（true）と、また進み始めたとき（false） */
  onStallChange?: (stalled: boolean) => void;
};

export type Media = {
  video: HTMLVideoElement;
  hls: Hls | undefined;
  /** 音を出している要素。副音声を別のファイルで鳴らしているときだけ video と別になる */
  sound?: HTMLMediaElement;
};

/**
 * ライブで最新から何本分（TARGETDURATION、セグメントは 2 秒で 3 秒になる）遅れて再生するか（hls.js の既定は 3 本で約 9 秒）。
 * CM は変換から受け取ったコマで見つけるので、セグメントを待たずに見つかる。遅れはセグメントを読み込む余裕の分だけでよい
 */
const LIVE_SYNC_DURATION_COUNT = 2;

/** hls.js が使えればそれで、使えなければ（iOS Safari など）video 要素のネイティブ再生で HLS を流す */
export const HlsVideo = ({
  src,
  fromStart = false,
  captions,
  onTimeUpdate,
  muted = false,
  disableRemotePlayback = false,
  onMedia,
  onStallChange,
}: Props) => {
  const ref = useRef<HTMLVideoElement>(null);
  const onMediaRef = useRef(onMedia);
  onMediaRef.current = onMedia;
  const onStallChangeRef = useRef(onStallChange);
  onStallChangeRef.current = onStallChange;
  const hasCaptions = captions !== undefined;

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
        onMediaRef.current?.({ video, hls: undefined });
        const stopWatch = watchStall({
          video,
          fragments: () => [],
          onStallChange: (stalled) => onStallChangeRef.current?.(stalled),
        });
        destroy = () => {
          stopWatch();
          onMediaRef.current?.(undefined);
          video.removeAttribute('src');
          video.load();
        };
        return;
      }
      // ライブは巻き戻せる区間が長くなるので、再生位置より前のバッファは 2 分だけ持つ
      // ライブは前に見た区間がプレイリストに残っているので、読み込みを始める位置を自分で決める（liveStartPosition）
      const hls = new Hls(
        fromStart
          ? { startPosition: 0 }
          : {
              backBufferLength: 120,
              autoStartLoad: false,
              liveSyncDurationCount: LIVE_SYNC_DURATION_COUNT,
            },
      );
      if (!fromStart) {
        // セグメントだけのプレイリストなので、MANIFEST_LOADED にセグメントの一覧が入っている
        hls.once(Hls.Events.MANIFEST_LOADED, (_, data) => {
          const details = data.levels[0]?.details;
          hls.startLoad(
            details?.live
              ? liveStartPosition(
                  details.fragments,
                  details.targetduration,
                  hls.config.liveSyncDurationCount,
                )
              : -1,
          );
        });
      }
      hls.loadSource(src);
      hls.attachMedia(video);
      hls.on(Hls.Events.MANIFEST_PARSED, () => {
        void video.play().catch(() => {});
      });
      onMediaRef.current?.({ video, hls });
      // 音声の抜けたセグメントで止まったら先へ進める（hls.js は読み込み済みとして扱い、自分では進めない）
      const stopWatch = watchStall({
        video,
        fragments: () => hls.levels[Math.max(hls.currentLevel, 0)]?.details?.fragments ?? [],
        onStallChange: (stalled) => onStallChangeRef.current?.(stalled),
      });
      destroy = () => {
        stopWatch();
        onMediaRef.current?.(undefined);
        hls.destroy();
      };
    });

    return () => {
      cancelled = true;
      destroy?.();
    };
  }, [src, fromStart]);

  // 字幕は再生をやり直すたびに付け直す。表示の切り替えでは再生をやり直さない
  useCaptionsLayer({
    attach: () => (hasCaptions && ref.current ? attachCaptions(ref.current) : undefined),
    deps: [src, fromStart, hasCaptions],
    visible: captions ?? false,
  });

  // React は muted を属性に反映しないので、要素に直接設定する（再生前に効いている必要がある）
  useEffect(() => {
    if (ref.current) ref.current.muted = muted;
  }, [muted]);

  return (
    <video
      ref={ref}
      className="player-video"
      // 操作部は自前（PlayerControls）。標準の操作部は字幕・全画面が二重になるので出さない
      controls={false}
      muted={muted}
      disableRemotePlayback={disableRemotePlayback}
      playsInline
      autoPlay
      onTimeUpdate={(e) => onTimeUpdate?.(e.currentTarget.currentTime)}
    >
      {/* ARIB 字幕は aribb24.js が canvas に描くので、track は空 */}
      <track kind="captions" />
    </video>
  );
};
