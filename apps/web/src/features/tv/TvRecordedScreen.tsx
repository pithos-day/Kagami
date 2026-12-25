import { useEffect, useMemo, useRef, useState } from 'react';
import { useChannels, useRecorded, useVideoDuration } from '../../api/epgstation/queries.ts';
import {
  reportTvPlayback,
  type Tv,
  type TvPlayback,
  type TvRecorded,
} from '../../api/kagami/tvs.ts';
import { t } from '../../i18n/index.ts';
import { fillsWideFrame } from '../../lib/broadcastAspect.ts';
import { clamp } from '../../lib/clamp.ts';
import { hasNoCm } from '../../lib/cmChannel.ts';
import { reachedRecordedEnd, tvSubAudioUrl } from '../../lib/tvRemote.ts';
import { ChannelLogo } from '../channels/ChannelLogo.tsx';
import { CommentLayer } from '../jikkyo/CommentLayer.tsx';
import { useRecordedComments } from '../jikkyo/recordedComments.ts';
import { BroadcastClock } from '../player/BroadcastClock.tsx';
import { attachStoredCaptions } from '../player/captions.ts';
import type { Media } from '../player/HlsVideo.tsx';
import { PlayerFrame } from '../player/pip.tsx';
import type { PlaybackHandle } from '../player/playbackHandle.tsx';
import { clockSetting } from '../player/playerPrefs.ts';
import { SessionPlayer } from '../player/SessionPlayer.tsx';
import { seekRecorded } from '../player/seek.ts';
import { startPlayback } from '../player/startPlayback.ts';
import { useSubAudio } from '../player/subAudio.ts';
import { useCaptionsLayer } from '../player/useCaptionsLayer.ts';
import { useWatchProgress } from '../recorded/watchProgress.ts';
import {
  RetryStatus,
  TvBanner,
  TvMedia,
  TvTransportSync,
  useAutoplayBlock,
  useCmUsed,
  useRetry,
  withTransportAge,
} from './tvScreenParts.tsx';
import { useRecordedCmWall } from './useTvCm.ts';
import { useTvQuality } from './useTvStream.ts';

/**
 * 録画を流す画面。スマホの録画のページで選んだ位置から流し、選んだ人の視聴位置を進める。
 * エンコード済みの mp4 はそのまま、TS は変換して流す。字幕と実況コメントは TV の設定に従う。
 * ライブに戻すのはリモコンでチャンネルを選んだとき（終わりまで流しても、そのまま止めておく）
 */
export const TvRecordedScreen = ({ tv, recorded }: { tv: Tv; recorded: TvRecorded }) => {
  const info = useRecorded(recorded.id);
  const channels = useChannels();
  const quality = useTvQuality(tv).value;
  const audio = tv.settings.audio ?? 'main';
  const duration = useVideoDuration(recorded.videoFileId);
  const saved = useRecordedComments(recorded.id);
  const saveProgress = useWatchProgress(recorded.id);
  const item = info.data;
  const file = item?.videoFiles?.find((f) => f.id === recorded.videoFileId);
  const channel = channels.data?.find((c) => c.id === item?.channelId);

  // 失敗したら少し待って、最後に流した位置から開き直す
  const positionRef = useRef(recorded.position);
  const [from, setFrom] = useState(recorded.position);
  const retry = useRetry(() => setFrom(positionRef.current));
  const { attempt } = retry;
  // TS は変換しながら流すので、リモコンで画質や音声を選んだら、いまの位置から変換し直す（mp4 はそのまま流し続ける）
  const stream = file?.type === 'ts' ? `${quality}:${audio}` : undefined;
  const [streamOfAttempt, setStreamOfAttempt] = useState(stream);
  if (streamOfAttempt !== stream) {
    setStreamOfAttempt(stream);
    setFrom(positionRef.current);
    retry.reset();
  }
  const reported = useRef<TvPlayback>(undefined);
  // 最後に動かしたリモコンの再生の操作。開いたときにあった操作はしない
  const seenCommand = useRef(tv.command?.seq ?? 0);
  // 再生位置（transport）を読んだ時刻。位置を読み直さずに送り直すときも、読んでからの時間を添える
  const transportAt = useRef(0);
  // 状態だけを変えても、再生位置（transport）は残して送り直す
  const report = (patch: Partial<TvPlayback>) => {
    const next: TvPlayback = {
      status: 'starting',
      ...reported.current,
      ...patch,
      channelId: 0,
      recordedId: recorded.id,
    };
    reported.current = next;
    void reportTvPlayback(withTransportAge(next, transportAt.current));
  };
  /** position 秒から開き直す（TS の変換済みより先へシークしたとき） */
  const restartAt = (position: number) => {
    positionRef.current = position;
    setFrom(position);
    retry.restart();
  };
  const fail = (message: string) => {
    // 終わりの近くで止まったのなら、開き直しても終わりから流すだけなので、終わりまで流したとする
    if (reachedRecordedEnd(positionRef.current, duration.data)) {
      report({ status: 'ended' });
      return;
    }
    retry.fail(message);
    report({ status: 'error', error: message });
  };
  // biome-ignore lint/correctness/useExhaustiveDependencies: 開き直したとき（attempt・stream）に知らせる
  useEffect(() => {
    report({ status: 'starting' });
  }, [attempt, stream]);
  // 録画かファイルが消されていたら、開き直しても流せないので知らせるだけにする
  let missing = info.error?.message;
  if (!info.error && item && !file) missing = t('tv.playOn.noFile');
  // biome-ignore lint/correctness/useExhaustiveDependencies: 理由が変わったときだけ知らせる
  useEffect(() => {
    if (missing !== undefined) report({ status: 'error', error: missing });
  }, [missing]);

  const onPosition = (position: number) => {
    positionRef.current = position;
    saveProgress(position);
  };
  const onStallChange = (stalled: boolean) => {
    const status = reported.current?.status;
    // TS の変換は終わりで止まるだけなので、終わりの近くで止まったら終わりまで流したとする
    if (stalled && reachedRecordedEnd(positionRef.current, duration.data)) {
      if (status !== 'ended') report({ status: 'ended' });
      return;
    }
    if (stalled ? status === 'playing' : status === 'stalled') {
      report({ status: stalled ? 'stalled' : 'playing' });
    }
  };
  // CM の区間（再生位置と同じ放送時刻）
  const cmUsed = useCmUsed();
  const { cm, fileStart } = useRecordedCmWall({
    recorded,
    item,
    duration: duration.data,
    noCm: hasNoCm(channel) || !cmUsed,
  });
  const clockOn = clockSetting.use();
  const archived =
    recorded.archive?.state === 'done' &&
    recorded.archive.encodedVideoFileId === recorded.videoFileId;

  /**
   * 再生バーの操作。録画の先頭からの秒（position）と放送時刻を fileStart で読み替える。
   * startPosition は TS の変換を始めた位置（mp4 なら undefined）
   */
  const playbackHandle = (
    media: Media,
    position: () => number,
    startPosition?: number,
  ): PlaybackHandle | undefined => {
    const durationSec = duration.data;
    if (fileStart === undefined || durationSec === undefined || !Number.isFinite(durationSec)) {
      return undefined;
    }
    const { video } = media;
    return {
      wallTime: () => fileStart + position() * 1000,
      seek: (wall) => {
        const target = clamp((wall - fileStart) / 1000, 0, durationSec);
        // 終わりまで流したあとに戻したときは、また流し始める
        const ended = video.ended || reported.current?.status === 'ended';
        if (startPosition === undefined) video.currentTime = target;
        else
          seekRecorded(
            video,
            { kind: 'recorded', duration: durationSec, offset: startPosition, onSeek: restartAt },
            target,
          );
        if (ended) void video.play().catch(() => {});
      },
    };
  };
  const transport = (media: Media, handle: PlaybackHandle | undefined) => {
    const durationSec = duration.data;
    if (!handle || fileStart === undefined || durationSec === undefined) return undefined;
    const { video } = media;
    const end = fileStart + durationSec * 1000;
    return (
      <TvTransportSync
        media={media}
        handle={handle}
        snapshot={() => {
          const wall = handle.wallTime();
          return wall === undefined
            ? undefined
            : { wall, paused: video.paused, from: fileStart, to: end, ranges: [[fileStart, end]] };
        }}
        command={tv.command}
        seen={seenCommand}
        onReport={(next) => {
          transportAt.current = Date.now();
          report({ transport: next });
        }}
        onResume={() => {
          const status = reported.current?.status;
          if (status === 'ended' || status === 'stalled') report({ status: 'playing' });
        }}
      />
    );
  };

  const sourceKey = `tv-recorded:${recorded.videoFileId}:${stream ?? 'file'}:${attempt}`;
  const autoplay = useAutoplayBlock(sourceKey);
  const controls = (media: Media, position: () => number, startPosition?: number) => {
    const handle = playbackHandle(media, position, startPosition);
    /** いま映っている場面の放送時刻（ファイルの先頭の放送時刻が分かるときだけ） */
    const wallTime = fileStart === undefined ? undefined : () => fileStart + position() * 1000;
    return (
      item && (
        <>
          {clockOn && wallTime && (
            // 時計の大きさと位置は映像の大きさ（コンテナクエリ）で決める
            <div className="pointer-events-none absolute inset-0 [container-type:size]">
              <BroadcastClock video={media.video} wallTime={wallTime} />
            </div>
          )}
          {tv.settings.comments && saved.available && wallTime && (
            <CommentLayer video={media.video} comments={saved.comments} wallTime={wallTime} />
          )}
          <TvMedia
            media={media}
            volume={tv.settings.volume}
            comments={undefined}
            datacast={null}
            cm={
              // handle があれば、ファイルの先頭の放送時刻と長さは分かっている
              cm && handle && fileStart !== undefined && duration.data !== undefined
                ? {
                    spans: cm,
                    position: handle.wallTime,
                    reachableEnd: () => fileStart + (duration.data ?? 0) * 1000,
                    seek: handle.seek,
                  }
                : undefined
            }
            transport={transport(media, handle)}
            onPlaying={() => {
              retry.succeeded();
              report({ status: 'playing', error: undefined });
            }}
            onEnded={() => report({ status: 'ended' })}
            autoplay={autoplay}
            history={{
              kind: 'recorded',
              recordedId: item.id,
              channelId: item.channelId ?? 0,
              name: item.name,
              startAt: item.startAt,
              endAt: item.endAt,
            }}
          />
        </>
      )
    );
  };

  return (
    <>
      {file?.type === 'encoded' && (
        <TvFileVideo
          key={sourceKey}
          src={`/api/epg/videos/${file.id}`}
          start={from}
          captionsUrl={
            archived && recorded.archive?.captions
              ? `/api/kagami/recorded/${recorded.id}/captions`
              : undefined
          }
          subAudioUrl={audio === 'sub' ? tvSubAudioUrl(recorded) : undefined}
          captions={tv.settings.captions ?? false}
          muted={tv.settings.muted ?? false}
          onTimeUpdate={onPosition}
          onError={fail}
          onAutoplayBlocked={autoplay.onBlocked}
          render={(media) => controls(media, () => media.video.currentTime)}
        />
      )}
      {file?.type === 'ts' && quality !== undefined && (
        <SessionPlayer
          key={sourceKey}
          source={{ kind: 'recorded', videoFileId: file.id, position: from, audio }}
          sourceKey={sourceKey}
          quality={quality}
          captions={tv.settings.captions ?? false}
          muted={tv.settings.muted ?? false}
          disableRemotePlayback
          onTimeUpdate={onPosition}
          onStallChange={onStallChange}
          onAutoplayBlocked={autoplay.onBlocked}
          onError={(e) => fail(e.message)}
          renderControls={(media, startPosition) =>
            controls(media, () => startPosition + media.video.currentTime, startPosition)
          }
        />
      )}
      {(!item || (file?.type === 'ts' && quality === undefined)) && missing === undefined && (
        <p className="tv-status">{t('player.transcode.preparing')}</p>
      )}
      {missing !== undefined && <p className="tv-status">{missing}</p>}
      <RetryStatus retry={retry} />
      <TvBanner
        bannerKey={`recorded:${recorded.id}:${recorded.requestedAt}`}
        logo={
          channel && (
            <ChannelLogo channelId={channel.id} name={channel.name} hasLogo={channel.hasLogoData} />
          )
        }
        channelName={channel?.name}
        program={item}
        notice={tv.notice}
      />
    </>
  );
};

/** エンコード済みの mp4 をそのまま流す。別に保存した字幕があれば重ね、副音声を選んだら映像の音の代わりに鳴らす */
const TvFileVideo = ({
  src,
  start,
  captionsUrl,
  subAudioUrl,
  captions,
  muted,
  onTimeUpdate,
  onError,
  onAutoplayBlocked,
  render,
}: {
  src: string;
  /** 流し始める位置（秒） */
  start: number;
  captionsUrl: string | undefined;
  /** 鳴らす副音声。主音声なら undefined */
  subAudioUrl: string | undefined;
  captions: boolean;
  muted: boolean;
  onTimeUpdate: (position: number) => void;
  onError: (message: string) => void;
  /** 音ありの自動再生を止められて、音を消して再生したとき */
  onAutoplayBlocked: () => void;
  render: (media: Media) => React.ReactNode;
}) => {
  const [video, setVideo] = useState<HTMLVideoElement | null>(null);
  const [sub, setSub] = useState<HTMLAudioElement | null>(null);
  // 1440×1080 の放送の mp4 は、TV の Chromium では 4:3 で出て左右に黒帯が出るので、16:9 の画面いっぱいに広げる
  const [wide, setWide] = useState(false);
  useCaptionsLayer({
    attach: () => (video && captionsUrl ? attachStoredCaptions(video, captionsUrl) : undefined),
    deps: [video, captionsUrl],
    visible: captions,
  });
  useSubAudio(video, sub, muted);
  // 再生はここで始める（TvMedia は始めない）
  const onAutoplayBlockedRef = useRef(onAutoplayBlocked);
  onAutoplayBlockedRef.current = onAutoplayBlocked;
  useEffect(() => {
    if (video) void startPlayback(video, () => onAutoplayBlockedRef.current());
  }, [video]);
  const media = useMemo<Media | undefined>(
    () => (video ? { video, hls: undefined, sound: sub ?? undefined } : undefined),
    [video, sub],
  );

  return (
    <PlayerFrame>
      <video
        ref={setVideo}
        className={wide ? 'player-video tv-fill' : 'player-video'}
        src={src}
        playsInline
        disableRemotePlayback
        onLoadedMetadata={(e) => {
          const v = e.currentTarget;
          setWide(fillsWideFrame(v.videoWidth, v.videoHeight));
          if (start) v.currentTime = start;
        }}
        onResize={(e) =>
          setWide(fillsWideFrame(e.currentTarget.videoWidth, e.currentTarget.videoHeight))
        }
        onTimeUpdate={(e) => onTimeUpdate(e.currentTarget.currentTime)}
        onError={(e) => onError(e.currentTarget.error?.message || t('player.transcode.failed'))}
      >
        <track kind="captions" />
      </video>
      {subAudioUrl && (
        <audio ref={setSub} src={subAudioUrl} preload="auto">
          <track kind="captions" />
        </audio>
      )}
      {media && render(media)}
    </PlayerFrame>
  );
};
