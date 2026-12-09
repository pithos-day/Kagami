import { type ComponentProps, type ReactNode, useEffect, useRef, useState } from 'react';
import { attachStoredCaptions } from './captions.ts';
import type { Media } from './HlsVideo.tsx';
import { PlayerControls, type ProgramSpan } from './PlayerControls.tsx';
import { PlayerFrame } from './pip.tsx';
import type { AudioTrack } from './session.ts';
import type { Range } from './timeline.ts';
import { useCaptionsLayer } from './useCaptionsLayer.ts';
import { useCaptionsSetting } from './useCaptionsSetting.ts';

type Props = {
  src: string;
  /** 映像と操作部の間に重ねるもの（実況コメントなど） */
  overlay?: (media: Media) => ReactNode;
  comments?: ComponentProps<typeof PlayerControls>['comments'];
  heatmap?: ComponentProps<typeof PlayerControls>['heatmap'];
  cm?: ComponentProps<typeof PlayerControls>['cm'];
  speed?: ComponentProps<typeof PlayerControls>['speed'];
  broadcastStart?: number;
  info?: ComponentProps<typeof PlayerControls>['info'];
  history?: ComponentProps<typeof PlayerControls>['history'];
  /** 再生を始める位置（秒） */
  start?: number;
  /** 再生位置（秒）が進んだとき */
  onTimeUpdate?: (position: number) => void;
  /** 別に保存した字幕のデータ（Kagami がエンコードした mp4 のとき） */
  captionsUrl?: string;
  /** 別に保存した副音声（二か国語・副音声のある番組のとき） */
  subAudioUrl?: string;
  /** ファイルの中の番組の位置。時間を番組の開始から数える */
  program?: ProgramSpan;
  /** EPGStation の録画ファイル。再生バーにカーソルを合わせた位置の画像に使う */
  videoFileId?: number;
  /** 受信の途切れを黒で埋めた区間（秒） */
  gaps?: readonly Range[];
  clip?: ComponentProps<typeof PlayerControls>['clip'];
};

/** 副音声と映像の再生位置がこれ以上ずれたら合わせ直す（秒） */
const SUB_AUDIO_DRIFT = 0.3;

/** エンコード済みの動画ファイルを、自前の操作部で再生する */
export const VideoFilePlayer = ({
  src,
  overlay,
  comments,
  heatmap,
  cm,
  speed,
  broadcastStart,
  info,
  history,
  start,
  onTimeUpdate,
  captionsUrl,
  subAudioUrl,
  program,
  videoFileId,
  gaps,
  clip,
}: Props) => {
  const playerRef = useRef<HTMLDivElement>(null);
  const [video, setVideo] = useState<HTMLVideoElement | null>(null);
  const [captions, setCaptions] = useCaptionsSetting();
  const [audio, setAudio] = useState<AudioTrack>('main');
  const [subElement, setSubElement] = useState<HTMLAudioElement | null>(null);
  const sub = audio === 'sub' && subAudioUrl ? subElement : null;

  // 保存した字幕を重ねる。字幕が読めなくても再生は続ける
  useCaptionsLayer({
    attach: () => (video && captionsUrl ? attachStoredCaptions(video, captionsUrl) : undefined),
    deps: [video, captionsUrl],
    visible: captions,
  });
  useSyncedAudio(video, sub);

  const media: Media | undefined = video
    ? { video, hls: undefined, sound: sub ?? undefined }
    : undefined;
  return (
    <PlayerFrame ref={playerRef}>
      <video
        ref={setVideo}
        className="player-video"
        src={src}
        playsInline
        autoPlay
        onLoadedMetadata={(e) => {
          if (start) e.currentTarget.currentTime = start;
        }}
        onTimeUpdate={(e) => onTimeUpdate?.(e.currentTarget.currentTime)}
      >
        <track kind="captions" />
      </video>
      {/* 副音声を選んだときだけ、映像の音を消してこちらを鳴らす（字幕は映像に重ねて出す） */}
      {subAudioUrl && (
        <audio ref={setSubElement} src={subAudioUrl} preload="auto">
          <track kind="captions" />
        </audio>
      )}
      {media && overlay?.(media)}
      {media && (
        <PlayerControls
          media={media}
          timeline={{ kind: 'file', program, videoFileId, gaps }}
          fullscreenTarget={playerRef}
          captions={captionsUrl ? { value: captions, onChange: setCaptions } : undefined}
          comments={comments}
          heatmap={heatmap}
          cm={cm}
          speed={speed}
          broadcastStart={broadcastStart}
          info={info}
          history={history}
          clip={clip}
          audio={
            subAudioUrl
              ? {
                  value: audio,
                  onChange: (next) => {
                    const element = subElement;
                    if (!video || !element) return;
                    // 音量とミュートを引き継いでから切り替える（音を出す要素が変わる）
                    if (next === 'sub') {
                      element.volume = video.volume;
                      element.muted = video.muted;
                      video.muted = true;
                      // iOS は操作の中で再生を始めないと音が出ないので、ここで一度鳴らし始める
                      element.currentTime = video.currentTime;
                      if (!video.paused) void element.play().catch(() => {});
                    } else {
                      video.volume = element.volume;
                      video.muted = element.muted;
                      element.pause();
                    }
                    setAudio(next);
                  },
                }
              : undefined
          }
        />
      )}
    </PlayerFrame>
  );
};

/** 副音声の audio を video の再生・一時停止・シーク・速度に合わせる */
const useSyncedAudio = (video: HTMLVideoElement | null, audio: HTMLAudioElement | null) => {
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
