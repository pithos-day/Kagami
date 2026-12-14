import type Hls from 'hls.js';
import { useEffect, useRef } from 'react';
import { LIVE_SYNC_DELAY_MS } from '../../lib/liveSync.ts';
import { attachCaptions } from './captions.ts';
import { liveStartPosition, liveStartWait } from './liveStart.ts';
import { attachLiveSync } from './liveSync.ts';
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
  /**
   * ライブを、どの端末でも同じ放送時刻（いまから LIVE_SYNC_DELAY_MS 前）で流す。
   * 再生を始めるときの値を使う（途中で変えても、再生し直すまで効かない）
   */
  liveSync?: boolean;
};

/**
 * 合わせて流すとき、hls.js がプレイリストの末尾から何秒手前で始めるか。末尾は放送時刻より 1 秒ほど遅れて届くので、
 * その分を引いて、始めた位置が合わせる位置の近くになるようにする（細かいずれは attachLiveSync が詰める）
 */
const LIVE_SYNC_START_BEHIND = LIVE_SYNC_DELAY_MS / 1000 - 1;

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
  disableRemotePlayback = false,
  onMedia,
  onStallChange,
  liveSync = false,
}: Props) => {
  const ref = useRef<HTMLVideoElement>(null);
  const liveSyncRef = useRef(liveSync);
  liveSyncRef.current = liveSync;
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
    let startTimer: ReturnType<typeof setTimeout> | undefined;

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
      const sync = !fromStart && liveSyncRef.current;
      const hls = new Hls(
        fromStart
          ? { startPosition: 0 }
          : {
              backBufferLength: 120,
              autoStartLoad: false,
              ...(sync && { liveSyncDuration: LIVE_SYNC_START_BEHIND }),
            },
      );
      if (!fromStart) {
        // セグメントだけのプレイリストなので、MANIFEST_LOADED にセグメントの一覧が入っている
        hls.once(Hls.Events.MANIFEST_LOADED, (_, data) => {
          const details = data.levels[0]?.details;
          if (!details?.live) {
            hls.startLoad(-1);
            return;
          }
          const { fragments, targetduration } = details;
          const behind =
            hls.config.liveSyncDuration ?? hls.config.liveSyncDurationCount * targetduration;
          const position = liveStartPosition(fragments, behind);
          // 合わせて流すときは、変換し始めたばかりで遅れが足りなければ、足りるまで待ってから読み込む
          const wait = sync ? liveStartWait(fragments, behind) : 0;
          if (wait > 0) startTimer = setTimeout(() => hls.startLoad(position), wait * 1000);
          else hls.startLoad(position);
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
      const stopSync = sync ? attachLiveSync(video, hls) : undefined;
      destroy = () => {
        clearTimeout(startTimer);
        stopSync?.();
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
