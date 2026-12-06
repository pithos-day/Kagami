import { type ComponentProps, type ReactNode, useEffect, useRef, useState } from 'react';
import { attachStoredCaptions, type Captions } from './captions.ts';
import type { Media } from './HlsVideo.tsx';
import { PlayerControls, type ProgramSpan } from './PlayerControls.tsx';
import type { AudioTrack } from './session.ts';
import { useCaptionsSetting } from './useCaptionsSetting.ts';

type Props = {
  src: string;
  /** 映像と操作部の間に重ねるもの（実況コメントなど） */
  overlay?: (media: Media) => ReactNode;
  comments?: ComponentProps<typeof PlayerControls>['comments'];
  heatmap?: ComponentProps<typeof PlayerControls>['heatmap'];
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
};

/** 副音声と映像の再生位置がこれ以上ずれたら合わせ直す（秒） */
const SUB_AUDIO_DRIFT = 0.3;

/** エンコード済みの動画ファイルを、自前の操作部で再生する */
export const VideoFilePlayer = ({
  src,
  overlay,
  comments,
  heatmap,
  start,
  onTimeUpdate,
  captionsUrl,
  subAudioUrl,
  program,
}: Props) => {
  const playerRef = useRef<HTMLDivElement>(null);
  const [video, setVideo] = useState<HTMLVideoElement | null>(null);
  const [captions, setCaptions] = useCaptionsSetting();
  const [audio, setAudio] = useState<AudioTrack>('main');
  const [subElement, setSubElement] = useState<HTMLAudioElement | null>(null);
  const sub = audio === 'sub' && subAudioUrl ? subElement : null;

  useStoredCaptions(video, captionsUrl, captions);
  useSyncedAudio(video, sub);

  const media: Media | undefined = video
    ? { video, hls: undefined, sound: sub ?? undefined }
    : undefined;
  return (
    <div className="player" ref={playerRef}>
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
          timeline={{ kind: 'file', program }}
          fullscreenTarget={playerRef}
          captions={captionsUrl ? { value: captions, onChange: setCaptions } : undefined}
          comments={comments}
          heatmap={heatmap}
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
    </div>
  );
};

/** 保存した字幕を video に重ねる。表示の切り替えは読み込み直さずに済ませる */
const useStoredCaptions = (
  video: HTMLVideoElement | null,
  url: string | undefined,
  visible: boolean,
) => {
  const captionsRef = useRef<Captions>(undefined);
  const visibleRef = useRef(visible);
  useEffect(() => {
    if (!video || !url) return;
    let cancelled = false;
    void attachStoredCaptions(video, url)
      .then((attached) => {
        if (cancelled) return attached.destroy();
        attached.setVisible(visibleRef.current);
        captionsRef.current = attached;
      })
      .catch(() => {
        // 字幕が読めなくても再生は続ける
      });
    return () => {
      cancelled = true;
      captionsRef.current?.destroy();
      captionsRef.current = undefined;
    };
  }, [video, url]);
  useEffect(() => {
    visibleRef.current = visible;
    captionsRef.current?.setVisible(visible);
  }, [visible]);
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
