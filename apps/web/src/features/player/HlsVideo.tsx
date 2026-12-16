import type Hls from 'hls.js';
import { LoaderCircle } from 'lucide-react';
import { useEffect, useRef, useState } from 'react';
import { t } from '../../i18n/index.ts';
import { attachCaptions } from './captions.ts';
import { LIVE_DELAY_SEC, liveDelayReached, liveStartPosition } from './liveStart.ts';
import { seekableEnd } from './seek.ts';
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
 * ライブなら、最新から LIVE_DELAY_SEC 遅れるまで待ってから再生する（録画などはすぐ再生する）。
 * 待っているあいだは onWaiting(true) を知らせる。止めるときに呼ぶ関数を返す
 */
const playWhenDelayed = (
  video: HTMLVideoElement,
  live: boolean,
  onWaiting: (waiting: boolean) => void,
): (() => void) => {
  let timer: ReturnType<typeof setInterval> | undefined;
  const tryPlay = () => {
    const reached =
      !live ||
      liveDelayReached({
        currentTime: video.currentTime,
        seekableEnd: seekableEnd(video),
        hasData: video.readyState >= HTMLMediaElement.HAVE_FUTURE_DATA,
      });
    if (!reached) return false;
    clearInterval(timer);
    onWaiting(false);
    void video.play().catch(() => {});
    return true;
  };
  if (!tryPlay()) {
    onWaiting(true);
    timer = setInterval(tryPlay, LIVE_WAIT_POLL_MS);
  }
  return () => clearInterval(timer);
};

/** 遅れがたまったかを見る間隔（ミリ秒） */
const LIVE_WAIT_POLL_MS = 200;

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
  // ライブで、最新から遅れるまで再生を待っている
  const [waiting, setWaiting] = useState(false);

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
        const stopPlay = playWhenDelayed(video, !fromStart, setWaiting);
        onMediaRef.current?.({ video, hls: undefined });
        const stopWatch = watchStall({
          video,
          fragments: () => [],
          onStallChange: (stalled) => onStallChangeRef.current?.(stalled),
        });
        destroy = () => {
          stopPlay();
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
              liveSyncDuration: LIVE_DELAY_SEC,
            },
      );
      if (!fromStart) {
        // セグメントだけのプレイリストなので、MANIFEST_LOADED にセグメントの一覧が入っている
        hls.once(Hls.Events.MANIFEST_LOADED, (_, data) => {
          const details = data.levels[0]?.details;
          hls.startLoad(details?.live ? liveStartPosition(details.fragments, LIVE_DELAY_SEC) : -1);
        });
      }
      hls.loadSource(src);
      hls.attachMedia(video);
      let stopPlay: (() => void) | undefined;
      hls.once(Hls.Events.MANIFEST_PARSED, () => {
        stopPlay = playWhenDelayed(video, !fromStart, setWaiting);
      });
      onMediaRef.current?.({ video, hls });
      // 音声の抜けたセグメントで止まったら先へ進める（hls.js は読み込み済みとして扱い、自分では進めない）
      const stopWatch = watchStall({
        video,
        fragments: () => hls.levels[Math.max(hls.currentLevel, 0)]?.details?.fragments ?? [],
        onStallChange: (stalled) => onStallChangeRef.current?.(stalled),
      });
      destroy = () => {
        stopPlay?.();
        stopWatch();
        onMediaRef.current?.(undefined);
        hls.destroy();
      };
    });

    return () => {
      cancelled = true;
      destroy?.();
      setWaiting(false);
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
    <>
      <video
        ref={ref}
        className="player-video"
        // 操作部は自前（PlayerControls）。標準の操作部は字幕・全画面が二重になるので出さない
        controls={false}
        muted={muted}
        disableRemotePlayback={disableRemotePlayback}
        playsInline
        // ライブは最新から遅れるまで待ってから再生する（playWhenDelayed）
        autoPlay={fromStart}
        onTimeUpdate={(e) => onTimeUpdate?.(e.currentTarget.currentTime)}
      >
        {/* ARIB 字幕は aribb24.js が canvas に描くので、track は空 */}
        <track kind="captions" />
      </video>
      {waiting && (
        <div className="player-waiting" role="status">
          <LoaderCircle className="size-8 animate-spin" aria-hidden />
          <span className="sr-only">{t('player.live.waiting')}</span>
        </div>
      )}
    </>
  );
};
