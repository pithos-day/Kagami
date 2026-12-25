import { cn } from 'cn';
import { Volume2, VolumeX } from 'lucide-react';
import { useEffect, useMemo, useRef, useState } from 'react';
import { useRecorded, useVideoDuration } from '../../api/epgstation/queries.ts';
import { serverClockOffset } from '../../api/kagami/clock.ts';
import type { Tv } from '../../api/kagami/tvs.ts';
import { t } from '../../i18n/index.ts';
import { clamp } from '../../lib/clamp.ts';
import { tvSubAudioUrl } from '../../lib/tvRemote.ts';
import { followStep, initialFollowState, parseSyncDelay, tvWallNow } from '../../lib/tvSync.ts';
import { currentTransport } from '../../lib/tvTransport.ts';
import { IconButton } from '../player/controlButtons.tsx';
import { HlsVideo, type Media } from '../player/HlsVideo.tsx';
import { LivePlaybackHandle, type PlaybackHandle } from '../player/playbackHandle.tsx';
import type { AudioTrack } from '../player/session.ts';
import { useSubAudio } from '../player/subAudio.ts';
import { usePlaybackSession } from '../player/usePlaybackSession.ts';
import { fileStartAt } from '../recorded/recordingStart.ts';
import { useTvLiveStream } from './useTvStream.ts';

/** TV に合わせ直す間隔 */
const FOLLOW_INTERVAL_MS = 250;
/** server の時計を聞き直す間隔（聞けなかったときと、時々のずれの測り直し） */
const CLOCK_RETRY_MS = 5000;

/**
 * リモコンの枠に出す、TV と同じ場面の映像（音は消して始める）。
 * ライブは TV と同じチャンネル・画質・音声で開くので、transcoder の同じ変換を見る（チューナーも増えない）。
 * TV が知らせた再生位置（server の時計の時刻つき）に、再生の速さを少し変えて寄せ続ける。
 * 手元の音のボタンは、リモコンの操作部と一緒に出し入れする（controlsShown）
 */
export const TvPreview = ({
  tv,
  programStart,
  programEnd,
  controlsShown,
}: {
  tv: Tv;
  programStart?: number;
  programEnd?: number;
  controlsShown: boolean;
}) => {
  const [muted, setMuted] = useState(true);
  const sound = (
    <div
      className={cn(
        'absolute top-1 right-11 z-[1] transition-opacity duration-200',
        controlsShown ? 'opacity-100' : 'pointer-events-none opacity-0',
      )}
    >
      <IconButton
        label={muted ? t('tv.preview.unmute') : t('tv.preview.mute')}
        onClick={() => setMuted((m) => !m)}
      >
        {muted ? <VolumeX className="size-5" /> : <Volume2 className="size-5" />}
      </IconButton>
    </div>
  );
  if (tv.recorded) {
    return (
      <TvRecordedPreview
        key={`${tv.recorded.id}:${tv.recorded.videoFileId}`}
        tv={tv}
        muted={muted}
        sound={sound}
      />
    );
  }
  if (tv.channelId === undefined) return null;
  return (
    <TvLivePreview
      key={tv.channelId}
      tv={tv}
      channelId={tv.channelId}
      programStart={programStart}
      programEnd={programEnd}
      muted={muted}
      sound={sound}
    />
  );
};

const TvLivePreview = ({
  tv,
  channelId,
  programStart,
  programEnd,
  muted,
  sound,
}: {
  tv: Tv;
  channelId: number;
  programStart?: number;
  programEnd?: number;
  muted: boolean;
  sound: React.ReactNode;
}) => {
  // TV と同じ画質・音声で開き、TV と同じ変換を見る（放送時刻をそのまま比べられ、チューナーも増えない）
  const { quality, audio } = useTvLiveStream(tv, channelId);
  if (quality === undefined) return <PreviewStatus text={t('player.transcode.preparing')} />;
  return (
    <TvLiveSession
      tv={tv}
      channelId={channelId}
      quality={quality}
      audio={audio}
      programStart={programStart}
      programEnd={programEnd}
      muted={muted}
      sound={sound}
    />
  );
};

const TvLiveSession = ({
  tv,
  channelId,
  quality,
  audio,
  programStart,
  programEnd,
  muted,
  sound,
}: {
  tv: Tv;
  channelId: number;
  quality: string;
  audio: AudioTrack;
  programStart?: number;
  programEnd?: number;
  muted: boolean;
  sound: React.ReactNode;
}) => {
  const source = useMemo(() => ({ kind: 'live' as const, channelId, audio }), [channelId, audio]);
  const session = usePlaybackSession(
    source,
    `tv-preview:${channelId}:${quality}:${audio}`,
    quality,
  );
  const [media, setMedia] = useState<Media>();
  const handle = useRef<PlaybackHandle>(undefined);
  const timeline = useMemo(
    () => ({ kind: 'live' as const, programStart, programEnd }),
    [programStart, programEnd],
  );
  if (session.status === 'error') return <PreviewStatus text={session.error.message} />;
  if (session.status !== 'ready') return <PreviewStatus text={t('player.transcode.preparing')} />;
  return (
    <div className="absolute inset-0">
      <HlsVideo src={session.playlistUrl} muted={muted} disableRemotePlayback onMedia={setMedia} />
      {media && (
        <>
          <LivePlaybackHandle media={media} timeline={timeline} handle={handle} />
          <FollowTv
            video={media.video}
            tv={tv}
            local={() => handle.current?.wallTime()}
            seek={(wall) => handle.current?.seek(wall)}
            available={() => handle.current?.ranges?.() ?? []}
          />
        </>
      )}
      {sound}
    </div>
  );
};

/** 録画の映像。エンコード済みの mp4 はそのまま開いて、TV と同じ位置に合わせる */
const TvRecordedPreview = ({
  tv,
  muted,
  sound,
}: {
  tv: Tv;
  muted: boolean;
  sound: React.ReactNode;
}) => {
  const recorded = tv.recorded;
  const info = useRecorded(recorded?.id ?? 0);
  const duration = useVideoDuration(recorded?.videoFileId);
  const [video, setVideo] = useState<HTMLVideoElement | null>(null);
  const [sub, setSub] = useState<HTMLAudioElement | null>(null);
  useSubAudio(video, sub, muted);
  const file = info.data?.videoFiles?.find((f) => f.id === recorded?.videoFileId);
  if (!recorded) return null;
  // TS は変換しながら流すので、TV に合わせて動かすたびに変換し直すことになる。mp4 だけにする
  if (file && file.type !== 'encoded')
    return <PreviewStatus text={t('tv.preview.tsUnavailable')} />;
  const fileStart =
    info.data && fileStartAt(info.data, recorded.videoFileId, recorded.archive, duration.data);
  const durationSec = duration.data;
  const subAudioUrl = tv.settings.audio === 'sub' ? tvSubAudioUrl(recorded) : undefined;
  return (
    <div className="absolute inset-0">
      {file && (
        <video
          ref={setVideo}
          className="size-full object-contain"
          src={`/api/epg/videos/${file.id}`}
          muted
          playsInline
          autoPlay
          disableRemotePlayback
        />
      )}
      {file && subAudioUrl && (
        <audio ref={setSub} src={subAudioUrl} preload="auto">
          <track kind="captions" />
        </audio>
      )}
      {video && fileStart !== undefined && durationSec !== undefined && (
        <FollowTv
          video={video}
          tv={tv}
          local={() => fileStart + video.currentTime * 1000}
          seek={(wall) => {
            video.currentTime = clamp((wall - fileStart) / 1000, 0, durationSec);
          }}
          // ファイルは Range で読めるので、どこへでも動ける
          available={() => [{ from: fileStart, to: fileStart + durationSec * 1000 }]}
        />
      )}
      {sound}
    </div>
  );
};

/**
 * 手元の video を TV の再生位置に寄せ続ける（寄せ方は followStep）。TV が止めていれば止め、流していれば流す。
 * 飛ぶ先をまだ読み込んでいないとき（開いた直後など）や、server の時計が分からないときは「合わせています」と出す
 */
const FollowTv = ({
  video,
  tv,
  local,
  seek,
  available,
}: {
  video: HTMLVideoElement;
  tv: Tv;
  /** 手元の再生位置の放送時刻 */
  local: () => number | undefined;
  seek: (wall: number) => void;
  available: () => readonly { from: number; to: number }[];
}) => {
  const latest = useRef({ tv, local, seek, available });
  latest.current = { tv, local, seek, available };
  const [waiting, setWaiting] = useState(false);

  useEffect(() => {
    // server の時計とのずれ。聞けないあいだは合わせない（ずれたまま合わせると、違う場面に寄せてしまう）
    let offset: number | undefined;
    let cancelled = false;
    const measure = () =>
      void serverClockOffset().then((o) => {
        if (!cancelled) offset = o;
      });
    measure();
    const remeasure = setInterval(measure, CLOCK_RETRY_MS);
    let state = initialFollowState;
    const follow = () => {
      const { tv: current, local: readLocal, seek: seekTo, available: ranges } = latest.current;
      const transport = currentTransport(current);
      const at = readLocal();
      if (offset === undefined || !transport || at === undefined) {
        setWaiting(true);
        return;
      }
      const playing = current.playback?.status === 'playing';
      const delay = parseSyncDelay(current.preferences?.['kagami.tv.syncDelay']);
      const target = tvWallNow(transport, Date.now() + offset, playing, delay);
      if (target === undefined) {
        setWaiting(true);
        return;
      }
      const step = followStep(
        {
          local: at,
          target,
          available: ranges(),
          // TV が止めている・止まっている（読み込み中・失敗）ときは、手元も止めて TV の位置に合わせる
          tvHeld: transport.paused === true || !playing,
          ready: !video.seeking && video.readyState >= HTMLMediaElement.HAVE_FUTURE_DATA,
          now: Date.now(),
        },
        state,
      );
      state = step.state;
      const action = step.action;
      setWaiting(action.kind === 'wait');
      switch (action.kind) {
        case 'hold':
          return;
        case 'pause':
          if (!video.paused) video.pause();
          video.playbackRate = 1;
          if (action.seek !== undefined) seekTo(action.seek);
          return;
        case 'seek':
          video.playbackRate = 1;
          seekTo(action.wall);
          break;
        case 'wait':
          video.playbackRate = 1;
          break;
        case 'rate':
          video.playbackRate = action.rate;
          break;
      }
      if (video.paused) void video.play().catch(() => {});
    };
    const id = setInterval(follow, FOLLOW_INTERVAL_MS);
    return () => {
      cancelled = true;
      clearInterval(id);
      clearInterval(remeasure);
      video.playbackRate = 1;
    };
  }, [video]);

  return waiting ? (
    <p className="pointer-events-none absolute top-12 left-1/2 m-0 -translate-x-1/2 rounded bg-black/70 px-2 py-0.5 text-xs whitespace-nowrap text-white/80">
      {t('tv.preview.syncing')}
    </p>
  ) : null;
};

const PreviewStatus = ({ text }: { text: string }) => (
  <p className="pointer-events-none absolute inset-x-0 top-1/4 m-0 px-4 text-center text-sm text-white/70">
    {text}
  </p>
);
