import { useQueryClient } from '@tanstack/react-query';
import { lazy, Suspense, useEffect, useMemo, useRef, useState } from 'react';
import {
  useBroadcasting,
  useChannels,
  useRecorded,
  useVideoDuration,
} from '../../api/epgstation/queries.ts';
import { serverClockOffset } from '../../api/kagami/clock.ts';
import {
  fetchTvSelf,
  pollTvPairing,
  reportTvPlayback,
  startTvPairing,
  type Tv,
  type TvCommand,
  type TvDatacast,
  type TvKey,
  type TvPairing,
  type TvPlayback,
  type TvRecorded,
  type TvTransport,
} from '../../api/kagami/tvs.ts';
import { t } from '../../i18n/index.ts';
import { fillsWideFrame } from '../../lib/broadcastAspect.ts';
import { hasNoCm } from '../../lib/cmChannel.ts';
import type { Span } from '../../lib/cmDetect.ts';
import { CM_SKIP_MIN_REMAINING_SEC, cmSkipTarget, ScaledVolume } from '../../lib/cmEffect.ts';
import { cmTargetFile } from '../../lib/recordedCm.ts';
import { formatRange, formatTime } from '../../lib/time.ts';
import {
  nextDatacastKey,
  reachedRecordedEnd,
  retryDelay,
  tvDatacastReport,
} from '../../lib/tvRemote.ts';
import { nextCommand } from '../../lib/tvTransport.ts';
import { useNow } from '../../lib/useNow.ts';
import { ChannelLogo } from '../channels/ChannelLogo.tsx';
import { type DatacastStatus, datacastDisabledReason } from '../datacast/availability.ts';
import type { Remote } from '../datacast/DataBroadcast.tsx';
import { useWatchHistory } from '../history/useWatchHistory.ts';
import { CommentLayer } from '../jikkyo/CommentLayer.tsx';
import { LiveComments } from '../jikkyo/LiveComments.tsx';
import { useRecordedComments } from '../jikkyo/recordedComments.ts';
import type { JikkyoComment } from '../jikkyo/socket.ts';
import { useJikkyo } from '../jikkyo/useJikkyo.ts';
import { useLiveCommentFeed } from '../jikkyo/useLiveCommentFeed.ts';
import { BroadcastClock } from '../player/BroadcastClock.tsx';
import { useQualities } from '../player/backend.ts';
import { attachStoredCaptions } from '../player/captions.ts';
import { useLiveCm, useRecordedCm } from '../player/cmMarks.ts';
import { useCmAutoSkip, useCmEffect } from '../player/cmPlayback.ts';
import type { Media } from '../player/HlsVideo.tsx';
import { PlayerFrame } from '../player/pip.tsx';
import { LivePlaybackHandle, type PlaybackHandle } from '../player/playbackHandle.tsx';
import { autoSkipCmSetting, clockSetting, cmEffectSetting } from '../player/playerPrefs.ts';
import { SessionPlayer } from '../player/SessionPlayer.tsx';
import { signalLevel } from '../player/SignalBars.tsx';
import { seekableEnd, seekRecorded } from '../player/seek.ts';
import type { Signal } from '../player/session.ts';
import { isAtLiveEdge, liveBarRange, type Range, rangesFrom } from '../player/timeline.ts';
import { useCaptionsLayer } from '../player/useCaptionsLayer.ts';
import { fileStartAt, startedLate } from '../recorded/recordingStart.ts';
import { useWatchProgress } from '../recorded/watchProgress.ts';
import { useApplyTvPreferences } from './tvPreferences.ts';

// web-bml とフォントは大きいので、データ放送を出すときだけ読み込む
const DataBroadcast = lazy(() =>
  import('../datacast/DataBroadcast.tsx').then((m) => ({ default: m.DataBroadcast })),
);

/** 登録の状態を聞き直す間隔 */
const PAIRING_POLL_MS = 2000;
/** server とつながらなかったときに、やり直すまでの時間 */
const RECONNECT_MS = 5000;
/** チャンネルを変えたときに番組の情報を出しておく時間 */
const BANNER_MS = 6000;
/** TV が自分でチャンネルを変えたときの知らせを出しておく時間 */
const NOTICE_MS = 10000;
/**
 * 再生位置を知らせる間隔。リモコンはあいだを見積もるので、再生・一時停止・シークのときのほかはこれで足りる
 * （手元の画面で TV と同じ場面を流すときも、TV の再生の速さはほぼ変わらないので、ずれはたまらない）
 */
const TRANSPORT_REPORT_MS = 5000;

type SelfState =
  | { status: 'loading' }
  | { status: 'unregistered' }
  | { status: 'ready'; tv: Tv; online: boolean };

/**
 * 自分（TV）の状態。server から SSE で受け取り続け、切れたらつなぎ直す。
 * 登録が消されたら unregistered に戻る
 */
const useTvSelf = (generation: number): SelfState => {
  const [state, setState] = useState<SelfState>({ status: 'loading' });

  // biome-ignore lint/correctness/useExhaustiveDependencies: 登録し直したとき（generation）につなぎ直す
  useEffect(() => {
    let cancelled = false;
    let source: EventSource | undefined;
    let timer: ReturnType<typeof setTimeout> | undefined;
    const retry = () => {
      timer = setTimeout(() => void connect(), RECONNECT_MS);
    };
    const connect = async () => {
      source?.close();
      let tv: Tv | undefined;
      try {
        tv = await fetchTvSelf();
      } catch {
        if (cancelled) return;
        setState((s) => (s.status === 'ready' ? { ...s, online: false } : s));
        retry();
        return;
      }
      if (cancelled) return;
      if (!tv) {
        setState({ status: 'unregistered' });
        return;
      }
      setState({ status: 'ready', tv, online: true });
      source = new EventSource('/api/tv/events');
      source.onmessage = (event: MessageEvent<string>) => {
        setState({ status: 'ready', tv: JSON.parse(event.data) as Tv, online: true });
      };
      source.onerror = () => {
        setState((s) => (s.status === 'ready' ? { ...s, online: false } : s));
        // ブラウザがつなぎ直せなかったとき（登録を消されて 401 になったなど）は、自分でやり直す
        if (source?.readyState === EventSource.CLOSED) {
          source.close();
          retry();
        }
      };
    };
    void connect();
    return () => {
      cancelled = true;
      clearTimeout(timer);
      source?.close();
    };
  }, [generation]);

  return state;
};

/**
 * テレビにつないだ端末（ラズパイの Chromium など）で全画面に開く視聴用ページ。
 * ログインせずに開き、管理者がコードで登録すると、スマホからの操作で再生する
 */
export const TvPage = () => {
  const [generation, setGeneration] = useState(0);
  const self = useTvSelf(generation);
  useApplyTvPreferences(self.status === 'ready' ? self.tv.preferences : undefined);

  return (
    <div className="tv-page">
      {self.status === 'unregistered' && (
        <TvPairingScreen onApproved={() => setGeneration((g) => g + 1)} />
      )}
      {self.status === 'ready' &&
        (self.tv.power && self.tv.recorded ? (
          // 同じ録画を選び直したとき（requestedAt）も開き直す
          <TvRecordedScreen
            key={`${self.tv.recorded.id}:${self.tv.recorded.videoFileId}:${self.tv.recorded.requestedAt}`}
            tv={self.tv}
            recorded={self.tv.recorded}
          />
        ) : self.tv.power && self.tv.channelId ? (
          <TvScreen tv={self.tv} channelId={self.tv.channelId} />
        ) : (
          <TvStandby tv={self.tv} />
        ))}
      {self.status === 'ready' && !self.online && (
        <p className="tv-offline">{t('tv.screen.reconnecting')}</p>
      )}
    </div>
  );
};

const remoteUrl = () => `${window.location.origin}/remote`;

/** 登録用のコードを出し、管理者が入力するのを待つ。期限が切れたら新しいコードにする */
const TvPairingScreen = ({ onApproved }: { onApproved: () => void }) => {
  const [pairing, setPairing] = useState<TvPairing>();
  const [error, setError] = useState<string>();
  const onApprovedRef = useRef(onApproved);
  onApprovedRef.current = onApproved;

  useEffect(() => {
    let cancelled = false;
    let timer: ReturnType<typeof setTimeout> | undefined;
    let current: TvPairing | undefined;
    const tick = async () => {
      try {
        if (!current) {
          current = await startTvPairing();
          if (cancelled) return;
          setPairing(current);
          setError(undefined);
        }
        const status = await pollTvPairing(current.id);
        if (cancelled) return;
        if (status === 'approved') {
          onApprovedRef.current();
          return;
        }
        if (status === 'expired') current = undefined;
      } catch (e) {
        if (cancelled) return;
        current = undefined;
        setError(e instanceof Error ? e.message : String(e));
      }
      timer = setTimeout(() => void tick(), PAIRING_POLL_MS);
    };
    void tick();
    return () => {
      cancelled = true;
      clearTimeout(timer);
    };
  }, []);

  return (
    <div className="tv-center">
      <h1 className="tv-title">{t('tv.pairing.title')}</h1>
      <p className="tv-text">{t('tv.pairing.howto', { url: remoteUrl() })}</p>
      <p className="tv-code">{pairing?.code ?? '------'}</p>
      {error && <p className="tv-text tv-error">{error}</p>}
    </div>
  );
};

/** オフのあいだに出す画面。時計と、スマホからつける方法 */
const TvStandby = ({ tv }: { tv: Tv }) => {
  const now = useNow(1000);
  return (
    <div className="tv-center tv-standby">
      <p className="tv-clock">{formatTime(now)}</p>
      <p className="tv-text">{tv.name}</p>
      <p className="tv-text tv-muted">{t('tv.standby.howto', { url: remoteUrl() })}</p>
    </div>
  );
};

/**
 * 失敗したら retryDelay(failures) 待って開き直す（attempt を増やす）。onRetry は待ったあと、開き直す前に呼ぶ。
 * 再生が始まったら succeeded で失敗の数を戻す
 */
const useRetry = (onRetry?: () => void) => {
  const [attempt, setAttempt] = useState(0);
  const [failures, setFailures] = useState(0);
  const [error, setError] = useState<string>();
  const onRetryRef = useRef(onRetry);
  onRetryRef.current = onRetry;
  useEffect(() => {
    if (error === undefined) return;
    const id = setTimeout(() => {
      setError(undefined);
      onRetryRef.current?.();
      setAttempt((a) => a + 1);
    }, retryDelay(failures));
    return () => clearTimeout(id);
  }, [error, failures]);
  return {
    attempt,
    failures,
    error,
    fail: (message: string) => {
      setError(message);
      setFailures((f) => f + 1);
    },
    succeeded: () => setFailures(0),
    /** 待たずにすぐ開き直す */
    restart: () => {
      setError(undefined);
      setAttempt((a) => a + 1);
    },
    /** 別のものを流し始めたので、失敗を数え直す */
    reset: () => {
      setFailures(0);
      setError(undefined);
    },
  };
};

/** 開き直すのを待っているあいだの知らせ */
const RetryStatus = ({ retry }: { retry: ReturnType<typeof useRetry> }) =>
  retry.error !== undefined && (
    <p className="tv-status">
      {t('tv.screen.retrying', { seconds: retryDelay(retry.failures) / 1000 })}
    </p>
  );

/** 再生中の画面。チャンネルの番組を流し、字幕と実況コメントを重ねる */
const TvScreen = ({ tv, channelId }: { tv: Tv; channelId: number }) => {
  const channels = useChannels();
  const broadcasting = useBroadcasting();
  const qualities = useQualities();
  const channel = channels.data?.find((c) => c.id === channelId);
  const schedule = broadcasting.data?.find((s) => s.channel.id === channelId);
  const program = schedule?.programs[0];
  const jikkyo = useJikkyo(
    program && schedule
      ? {
          name: program.name,
          startAt: program.startAt,
          endAt: program.endAt,
          channelType: schedule.channel.channelType,
        }
      : undefined,
  );
  // CM の区間（CM の自動スキップと、CM の間の音量・明るさに使う）。NHK と、どちらも使わない設定では頼まない
  const quality = qualities.defaultName;
  const cmUsed = useCmUsed();
  const cm = useLiveCm(
    quality !== undefined ? { channelId, quality, audio: 'main' } : undefined,
    hasNoCm(channel) || !cmUsed,
  );
  // 再生位置を放送時刻で読む・動かす（リモコンの再生バーと CM の処理で使う）
  const handle = useRef<PlaybackHandle>(undefined);
  // コメントリストは出さないので、流すときだけ受信する
  const feed = useLiveCommentFeed(
    tv.settings.comments && jikkyo.available ? jikkyo.channel.id : undefined,
  );

  // 失敗したら少し待って開き直す（TV の前で再読み込みする人はいない）
  const retry = useRetry();
  const { attempt } = retry;
  const [channelOfAttempt, setChannelOfAttempt] = useState(channelId);
  if (channelOfAttempt !== channelId) {
    setChannelOfAttempt(channelId);
    retry.reset();
  }
  // server に知らせた再生の状態。受信状況とデータ放送の状態も一緒に送り直す（リモコンに出す）
  const reported = useRef<TvPlayback>(undefined);
  // 最後に動かしたリモコンの再生の操作。つけたときにあった操作はしない
  const seenCommand = useRef(tv.command?.seq ?? 0);
  // 再生位置（transport）を読んだ時刻。位置を読み直さずに送り直すときも、読んでからの時間を添える
  const transportAt = useRef(0);
  const report = (next: TvPlayback) => {
    reported.current = next;
    void reportTvPlayback(withTransportAge(next, transportAt.current));
  };
  const update = (patch: Partial<TvPlayback>) => {
    if (reported.current?.channelId === channelId) report({ ...reported.current, ...patch });
  };
  // biome-ignore lint/correctness/useExhaustiveDependencies: 開き直したとき（attempt）も知らせる。画質は手元の画面が同じ変換を開くのに使う
  useEffect(() => {
    report({ status: 'starting', channelId, quality });
  }, [channelId, attempt, quality]);

  const sourceKey = `tv:${channelId}:${attempt}`;
  // 画質の一覧は一度取れたら取り直さないので、取れないあいだ（transcoder が起動中など）は聞き直す
  const client = useQueryClient();
  useEffect(() => {
    if (quality !== undefined) return;
    const id = setInterval(
      () => void client.invalidateQueries({ queryKey: ['transcoderQualities'] }),
      RECONNECT_MS,
    );
    return () => clearInterval(id);
  }, [quality, client]);

  return (
    <>
      {quality !== undefined && (
        <SessionPlayer
          key={sourceKey}
          source={{ kind: 'live', channelId, audio: 'main' }}
          sourceKey={sourceKey}
          quality={quality}
          captions={tv.settings.captions ?? false}
          muted={tv.settings.muted ?? false}
          // TV でキャストすることはないので、映像の左上にキャストのボタンを出さない
          disableRemotePlayback
          onSignal={(signal) => {
            // アンテナの本数か色が変わったときだけ知らせる（リモコンにはそれしか出さない）
            if (!sameLevel(reported.current?.signal, signal)) update({ signal });
          }}
          onStallChange={(stalled) => {
            // 再生を始めたあとで止まったときだけ知らせる（開き始めや失敗の報告は上書きしない）
            const status = reported.current?.status;
            if (stalled ? status === 'playing' : status === 'stalled') {
              update({ status: stalled ? 'stalled' : 'playing' });
            }
          }}
          onError={(e) => {
            retry.fail(e.message);
            update({ status: 'error', error: e.message });
          }}
          renderControls={(media, _start, datacastUrl) => (
            <TvMedia
              media={media}
              volume={tv.settings.volume}
              comments={feed?.comments}
              cm={
                cm && {
                  spans: cm,
                  position: () => handle.current?.wallTime(),
                  reachableEnd: () => liveReachableEnd(media, handle.current),
                  seek: (wall) => handle.current?.seek(wall),
                }
              }
              transport={
                <TvLiveTransport
                  media={media}
                  handle={handle}
                  programStart={program?.startAt}
                  programEnd={program?.endAt}
                  command={tv.command}
                  seen={seenCommand}
                  onReport={(transport) => {
                    transportAt.current = Date.now();
                    update({ transport });
                  }}
                />
              }
              datacast={
                <TvDatacastLayer
                  url={datacastUrl}
                  programId={program?.id}
                  open={tv.datacastOpen ?? false}
                  pressed={tv.datacastKey}
                  video={media.video}
                  sound={media.sound ?? media.video}
                  onReport={(datacast) => update({ datacast })}
                />
              }
              onPlaying={() => {
                retry.succeeded();
                update({ status: 'playing', error: undefined });
              }}
              history={
                program && {
                  kind: 'live',
                  channelId,
                  programId: program.id,
                  name: program.name,
                  startAt: program.startAt,
                  endAt: program.endAt,
                }
              }
            />
          )}
        />
      )}
      {quality === undefined && <p className="tv-status">{t('player.transcode.preparing')}</p>}
      <RetryStatus retry={retry} />
      <TvBanner
        bannerKey={`${channelId}:${program?.id ?? ''}`}
        logo={
          channel && (
            <ChannelLogo channelId={channel.id} name={channel.name} hasLogo={channel.hasLogoData} />
          )
        }
        channelName={channel?.name}
        program={program}
        notice={tv.notice}
      />
    </>
  );
};

/**
 * 録画を流す画面。スマホの録画のページで選んだ位置から流し、選んだ人の視聴位置を進める。
 * エンコード済みの mp4 はそのまま、TS は変換して流す。字幕と実況コメントは TV の設定に従う。
 * ライブに戻すのはリモコンでチャンネルを選んだとき（終わりまで流しても、そのまま止めておく）
 */
const TvRecordedScreen = ({ tv, recorded }: { tv: Tv; recorded: TvRecorded }) => {
  const info = useRecorded(recorded.id);
  const channels = useChannels();
  const qualities = useQualities();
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
  const reported = useRef<TvPlayback>(undefined);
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
  const transportAt = useRef(0);
  const seenCommand = useRef(tv.command?.seq ?? 0);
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
  // biome-ignore lint/correctness/useExhaustiveDependencies: 開き直したとき（attempt）に知らせる
  useEffect(() => {
    report({ status: 'starting' });
  }, [attempt]);
  // 録画かファイルが消されていたら、開き直しても流せないので知らせるだけにする
  const missing = info.error
    ? info.error.message
    : item && !file
      ? t('tv.playOn.noFile')
      : undefined;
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
  const fileStart =
    item && fileStartAt(item, recorded.videoFileId, recorded.archive, duration.data);
  // CM の区間（ファイルの先頭からの秒）。mp4 にエンコードして検出したものを、その mp4 を流しているときだけ使う
  const cmUsed = useCmUsed();
  const recordedCm = useRecordedCm({
    recordedId: recorded.id,
    targetFileId: cmTargetFile(item?.videoFiles ?? undefined, recorded.archive?.encodedVideoFileId)
      ?.id,
    playingFileId: recorded.videoFileId,
    duration: duration.data,
    lateStart:
      item !== undefined && fileStart !== undefined && startedLate(item.startAt, fileStart),
    noCm: hasNoCm(channel) || !cmUsed,
    awaitingFile: false,
  });
  // 再生位置と同じ放送時刻にする
  const cm = useMemo(
    () =>
      fileStart === undefined || recordedCm.ranges.length === 0
        ? undefined
        : recordedCm.ranges.map((r) => ({
            from: fileStart + r.from * 1000,
            to: fileStart + r.to * 1000,
          })),
    [fileStart, recordedCm.ranges],
  );
  const clockOn = clockSetting.use();
  const archived =
    recorded.archive?.state === 'done' &&
    recorded.archive.encodedVideoFileId === recorded.videoFileId;
  const quality = qualities.defaultName;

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
        const target = Math.max(0, Math.min(durationSec, (wall - fileStart) / 1000));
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

  const controls = (media: Media, position: () => number, startPosition?: number) => {
    const handle = playbackHandle(media, position, startPosition);
    return (
      item && (
        <>
          {clockOn && fileStart !== undefined && (
            // 時計の大きさと位置は映像の大きさ（コンテナクエリ）で決める
            <div className="pointer-events-none absolute inset-0 [container-type:size]">
              <BroadcastClock video={media.video} wallTime={() => fileStart + position() * 1000} />
            </div>
          )}
          {tv.settings.comments && saved.available && fileStart !== undefined && (
            <CommentLayer
              video={media.video}
              comments={saved.comments}
              wallTime={() => fileStart + position() * 1000}
            />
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

  const sourceKey = `tv-recorded:${recorded.videoFileId}:${attempt}`;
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
          captions={tv.settings.captions ?? false}
          muted={tv.settings.muted ?? false}
          onTimeUpdate={onPosition}
          onError={fail}
          render={(media) => controls(media, () => media.video.currentTime)}
        />
      )}
      {file?.type === 'ts' && quality !== undefined && (
        <SessionPlayer
          key={sourceKey}
          source={{ kind: 'recorded', videoFileId: file.id, position: from, audio: 'main' }}
          sourceKey={sourceKey}
          quality={quality}
          captions={tv.settings.captions ?? false}
          muted={tv.settings.muted ?? false}
          disableRemotePlayback
          onTimeUpdate={onPosition}
          onStallChange={onStallChange}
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

/** エンコード済みの mp4 をそのまま流す。別に保存した字幕があれば重ねる */
const TvFileVideo = ({
  src,
  start,
  captionsUrl,
  captions,
  muted,
  onTimeUpdate,
  onError,
  render,
}: {
  src: string;
  /** 流し始める位置（秒） */
  start: number;
  captionsUrl: string | undefined;
  captions: boolean;
  muted: boolean;
  onTimeUpdate: (position: number) => void;
  onError: (message: string) => void;
  render: (media: Media) => React.ReactNode;
}) => {
  const [video, setVideo] = useState<HTMLVideoElement | null>(null);
  // 1440×1080 の放送の mp4 は、TV の Chromium では 4:3 で出て左右に黒帯が出るので、16:9 の画面いっぱいに広げる
  const [wide, setWide] = useState(false);
  useCaptionsLayer({
    attach: () => (video && captionsUrl ? attachStoredCaptions(video, captionsUrl) : undefined),
    deps: [video, captionsUrl],
    visible: captions,
  });
  // React は muted を属性に反映しないので、要素に直接設定する
  useEffect(() => {
    if (video) video.muted = muted;
  }, [video, muted]);
  const media = useMemo<Media | undefined>(
    () => (video ? { video, hls: undefined } : undefined),
    [video],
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
      {media && render(media)}
    </PlayerFrame>
  );
};

/** 再生が始まってからの処理。音量、視聴履歴、実況コメント、音ありの自動再生が止められたときの対処 */
const TvMedia = ({
  media,
  volume,
  comments,
  datacast,
  cm,
  transport,
  onPlaying,
  onEnded,
  history,
}: {
  media: Media;
  volume: number;
  comments: JikkyoComment[] | undefined;
  datacast: React.ReactNode;
  /** CM の区間（放送時刻）と、再生位置の読み方・動かし方。CM の自動スキップと、CM の間の音量・明るさに使う */
  cm?: TvCmSource;
  /** リモコンの再生バーとの同期（TvTransportSync） */
  transport?: React.ReactNode;
  onPlaying: () => void;
  /** 終わりまで流したとき（録画だけ） */
  onEnded?: () => void;
  history: Parameters<typeof useWatchHistory>[1];
}) => {
  const { video } = media;
  const onPlayingRef = useRef(onPlaying);
  onPlayingRef.current = onPlaying;
  const onEndedRef = useRef(onEnded);
  onEndedRef.current = onEnded;
  const [autoplayBlocked, setAutoplayBlocked] = useState(false);

  // CM の間は音量に倍率を掛けて下げるので、リモコンの音量は倍率を掛ける前の音量にする
  const sound = media.sound ?? video;
  const scaled = useMemo(() => new ScaledVolume(sound), [sound]);
  useEffect(() => {
    scaled.setUserVolume(Math.min(1, Math.max(0, volume / 100)));
  }, [scaled, volume]);

  useEffect(() => {
    const handler = () => onPlayingRef.current();
    video.addEventListener('playing', handler, { once: true });
    const ended = () => onEndedRef.current?.();
    video.addEventListener('ended', ended);
    return () => {
      video.removeEventListener('playing', handler);
      video.removeEventListener('ended', ended);
    };
  }, [video]);

  // キオスクの Chromium は音ありで自動再生できるようにして起動する。
  // 普通のブラウザで開いて音ありの再生を止められたとき（NotAllowedError）だけ、音を消して再生する
  useEffect(() => {
    let cancelled = false;
    video.play().catch((e: unknown) => {
      if (cancelled || !(e instanceof DOMException) || e.name !== 'NotAllowedError') return;
      video.muted = true;
      void video.play().catch(() => {});
      setAutoplayBlocked(true);
    });
    return () => {
      cancelled = true;
    };
  }, [video]);

  useWatchHistory(video, history);

  return (
    <>
      {datacast}
      {transport}
      {cm && <TvCm video={video} scaled={scaled} source={cm} />}
      {comments && <LiveComments media={media} comments={comments} />}
      {autoplayBlocked && (
        <button
          type="button"
          className="tv-status tv-unmute"
          onClick={() => {
            video.muted = false;
            setAutoplayBlocked(false);
          }}
        >
          {t('tv.screen.autoplayBlocked')}
        </button>
      )}
    </>
  );
};

/**
 * リモコンの再生バーとの同期。再生位置（放送時刻）を知らせ、リモコンの操作（シーク・一時停止・再生・ライブへ戻る）を動かす。
 * ライブのタイムシフトも録画も、同じ PlaybackHandle（放送時刻で読む・動く）で扱う
 */
const TvTransportSync = ({
  media,
  handle,
  snapshot,
  command,
  seen,
  onReport,
  onResume,
  goLive,
}: {
  media: Media;
  handle: PlaybackHandle | (() => PlaybackHandle | undefined);
  /** いまの再生位置。まだ分からなければ undefined（知らせない） */
  snapshot: () => Omit<TvTransport, 'age'> | undefined;
  command: TvCommand | undefined;
  /** 最後に動かした操作の番号。開き直しても同じ操作を二度しないよう、画面ごとに持つ */
  seen: React.RefObject<number>;
  onReport: (transport: TvTransport) => void;
  /** 再生が（また）始まったとき */
  onResume?: () => void;
  /** ライブの最新へ戻る（ライブだけ） */
  goLive?: () => void;
}) => {
  const { video } = media;
  const latest = useRef({ handle, snapshot, onReport, onResume, goLive });
  latest.current = { handle, snapshot, onReport, onResume, goLive };
  // server の時計とのずれ。分かったら、位置を読んだときの server の時計も知らせる（手元の画面が TV と同じ場面を流す）
  // 聞けなかったら時刻を付けずに知らせ、聞き直す（serverClockOffset は聞けた値をしばらく使い回し、時々聞き直す）
  const clockOffset = useRef<number>(undefined);
  useEffect(() => {
    let cancelled = false;
    const measure = () =>
      void serverClockOffset().then((offset) => {
        if (!cancelled) clockOffset.current = offset;
      });
    measure();
    const id = setInterval(measure, TRANSPORT_REPORT_MS);
    return () => {
      cancelled = true;
      clearInterval(id);
    };
  }, []);

  useEffect(() => {
    const send = () => {
      const snapshot = latest.current.snapshot();
      if (!snapshot) return;
      const offset = clockOffset.current;
      const at = offset === undefined ? undefined : Math.round(Date.now() + offset);
      // server は整数で受け取る
      const round = Math.round;
      latest.current.onReport({
        ...snapshot,
        wall: round(snapshot.wall),
        from: round(snapshot.from),
        to: round(snapshot.to),
        ranges: snapshot.ranges?.map(([a, b]) => [round(a), round(b)]),
        at,
      });
    };
    const resume = () => latest.current.onResume?.();
    const events = ['play', 'pause', 'seeked', 'playing'];
    for (const name of events) video.addEventListener(name, send);
    video.addEventListener('playing', resume);
    const id = setInterval(send, TRANSPORT_REPORT_MS);
    send();
    return () => {
      for (const name of events) video.removeEventListener(name, send);
      video.removeEventListener('playing', resume);
      clearInterval(id);
    };
  }, [video]);

  // 開き直したあと（シークで変換し直したなど）にまだ動かしていない操作があれば、ここで動かす
  useEffect(() => {
    const next = nextCommand(seen.current, command);
    if (command) seen.current = Math.max(seen.current, command.seq);
    if (!next) return;
    const { handle: h, goLive: live } = latest.current;
    const target = typeof h === 'function' ? h() : h;
    switch (next.action) {
      case 'seek':
        if (next.wall !== undefined) target?.seek(next.wall);
        break;
      case 'pause':
        video.pause();
        break;
      case 'play':
        void video.play().catch(() => {});
        break;
      case 'live':
        live?.();
        void video.play().catch(() => {});
        break;
    }
  }, [command, seen, video]);

  return null;
};

/** ライブのタイムシフトの再生バー。TV が受信した区間だけ巻き戻せる（録画中のファイルからの再生はしない） */
const TvLiveTransport = ({
  media,
  handle,
  programStart,
  programEnd,
  command,
  seen,
  onReport,
}: {
  media: Media;
  /** 再生位置を読む・動かすもの（LivePlaybackHandle が入れる） */
  handle: React.RefObject<PlaybackHandle | undefined>;
  programStart: number | undefined;
  programEnd: number | undefined;
  command: TvCommand | undefined;
  seen: React.RefObject<number>;
  onReport: (transport: TvTransport) => void;
}) => {
  const timeline = useMemo(
    () => ({ kind: 'live' as const, programStart, programEnd }),
    [programStart, programEnd],
  );
  const { video, hls } = media;
  const edge = () => hls?.liveSyncPosition ?? seekableEnd(video);
  return (
    <>
      <LivePlaybackHandle media={media} timeline={timeline} handle={handle} />
      <TvTransportSync
        media={media}
        handle={() => handle.current}
        snapshot={() => {
          const h = handle.current;
          const wall = h?.wallTime();
          if (!h || wall === undefined) return undefined;
          const now = Date.now();
          const ranges: Range[] = h.ranges?.() ?? [];
          const span = liveBarRange({ programStart, programEnd, earliest: ranges[0]?.from, now });
          return {
            wall,
            paused: video.paused,
            atLive: isAtLiveEdge({ wall, now, currentTime: video.currentTime, edge: edge() }),
            from: span.from,
            to: span.to,
            ranges: rangesFrom(ranges, span.from)
              .slice(-32)
              .map((r): [number, number] => [r.from, r.to]),
          };
        }}
        command={command}
        seen={seen}
        onReport={onReport}
        goLive={() => {
          video.currentTime = edge();
        }}
      />
    </>
  );
};

/** TV の外観設定で、CM の区間を使うか（CM の自動スキップがオンか、CM の間の音量・明るさを変えている） */
const useCmUsed = () => {
  const effect = cmEffectSetting.use();
  return autoSkipCmSetting.use() || effect.volume !== 100 || effect.brightness !== 100;
};

/** CM の区間（放送時刻）と、再生位置の読み方・動かし方 */
type TvCmSource = {
  spans: readonly Span[];
  position: () => number | undefined;
  /** 再生できるいちばん先の放送時刻（そこより先の CM の終わりへは飛べない） */
  reachableEnd: () => number;
  seek: (wall: number) => void;
};

/** CM を自動でスキップしたことを出しておく時間 */
const CM_SKIPPED_MS = 3000;

/**
 * TV の外観設定（プレイヤーと同じ設定）に従って、CM の区間で音量・明るさを変え、自動でスキップする。
 * 自動でスキップしたら、しばらく画面に知らせる
 */
const TvCm = ({
  video,
  scaled,
  source,
}: {
  video: HTMLVideoElement;
  scaled: ScaledVolume;
  source: TvCmSource;
}) => {
  const effect = cmEffectSetting.use();
  const autoSkip = autoSkipCmSetting.use();
  const latest = useRef(source);
  latest.current = source;
  const position = useRef(() => latest.current.position());
  useCmEffect(video, scaled, source.spans, effect, position);
  const [skipped, setSkipped] = useState(false);
  useEffect(() => {
    if (!skipped) return;
    const id = setTimeout(() => setSkipped(false), CM_SKIPPED_MS);
    return () => clearTimeout(id);
  }, [skipped]);
  useCmAutoSkip(
    video,
    autoSkip ? source.spans : undefined,
    () => {
      const s = latest.current;
      const to = cmSkipTarget(s.spans, s.position(), {
        minRemaining: CM_SKIP_MIN_REMAINING_SEC * 1000,
        reachableEnd: s.reachableEnd(),
      });
      return to === undefined ? undefined : { to, skip: () => s.seek(to) };
    },
    () => setSkipped(true),
  );
  return skipped ? <p className="tv-notice">{t('player.cmAutoSkipped')}</p> : null;
};

/**
 * ライブで再生できるいちばん先の放送時刻。最新を見ているときは飛べる先がない
 * （CM の区間は CM の長さの分まで来るので、終わりがまだ来ていないことがある）
 */
const liveReachableEnd = (media: Media, handle: PlaybackHandle | undefined) => {
  const wall = handle?.wallTime();
  const edge = media.hls?.liveSyncPosition ?? seekableEnd(media.video);
  if (isAtLiveEdge({ wall, now: Date.now(), currentTime: media.video.currentTime, edge })) {
    return Number.NEGATIVE_INFINITY;
  }
  const ranges = handle?.ranges?.() ?? [];
  return ranges.at(-1)?.to ?? Number.NEGATIVE_INFINITY;
};

/** 送る報告の再生位置に、位置を読んでから（takenAt）の時間を入れる。リモコンはこれで今の位置を見積もる */
const withTransportAge = (playback: TvPlayback, takenAt: number): TvPlayback =>
  playback.transport
    ? {
        ...playback,
        transport: { ...playback.transport, age: Math.max(0, Date.now() - takenAt) },
      }
    : playback;

const sameLevel = (a: Signal | undefined, b: Signal) => {
  if (!a) return false;
  const x = signalLevel(a);
  const y = signalLevel(b);
  return x.bars === y.bars && x.tone === y.tone;
};

const IDLE: DatacastStatus = { kind: 'idle' };

/**
 * データ放送。スマホのリモコンで出し入れし（open）、押したキー（pressed）を文書に渡す。
 * 出せるか、文書がどのキーを使うかを server に知らせ、リモコンで押せるボタンを決める。
 * 受信の状態はセッションと番組ごと（useDataBroadcast と同じ）
 */
const TvDatacastLayer = ({
  url,
  programId,
  open,
  pressed,
  video,
  sound,
  onReport,
}: {
  url: string | undefined;
  programId: number | undefined;
  open: boolean;
  pressed: TvKey | undefined;
  video: HTMLVideoElement;
  sound: HTMLMediaElement;
  onReport: (datacast: TvDatacast) => void;
}) => {
  const [status, setStatus] = useState<{ key: string; value: DatacastStatus }>();
  const [remote, setRemote] = useState<Remote>();
  const key = `${url}|${programId}`;
  const current = url !== undefined && status?.key === key ? status.value : IDLE;
  const disabledReason = datacastDisabledReason(url, current);
  const active = open && disabledReason === undefined && url !== undefined;
  const activeRemote = active ? remote : undefined;

  const report = tvDatacastReport(disabledReason, activeRemote);
  const reportKey = JSON.stringify(report);
  const onReportRef = useRef(onReport);
  onReportRef.current = onReport;
  // biome-ignore lint/correctness/useExhaustiveDependencies: 中身（reportKey）が変わったときだけ知らせる
  useEffect(() => {
    onReportRef.current(report);
  }, [reportKey]);

  // 開いたときにあったキーは押さず、そのあとに押されたキーだけを押す
  const seen = useRef(pressed?.seq ?? 0);
  const remoteRef = useRef(activeRemote);
  remoteRef.current = activeRemote;
  useEffect(() => {
    const code = nextDatacastKey(seen.current, pressed);
    if (pressed) seen.current = Math.max(seen.current, pressed.seq);
    if (code !== undefined) remoteRef.current?.press(code);
  }, [pressed]);

  return (
    active && (
      <Suspense fallback={null}>
        <DataBroadcast
          key={url}
          url={url}
          video={video}
          sound={sound}
          onStatus={(value) => setStatus({ key, value })}
          onRemote={setRemote}
        />
      </Suspense>
    )
  );
};

/** チャンネルや番組が変わったときに、しばらく番組の情報を出す。TV が自分で動いたときの知らせも出す */
const TvBanner = ({
  bannerKey,
  logo,
  channelName,
  program,
  notice,
}: {
  bannerKey: string;
  logo: React.ReactNode;
  channelName: string | undefined;
  program: { name: string; startAt: number; endAt: number } | undefined;
  notice: string | undefined;
}) => {
  const [shownKey, setShownKey] = useState<string>();
  const [shownNotice, setShownNotice] = useState<string>();
  useEffect(() => {
    setShownKey(bannerKey);
    const id = setTimeout(() => setShownKey(undefined), BANNER_MS);
    return () => clearTimeout(id);
  }, [bannerKey]);
  useEffect(() => {
    setShownNotice(notice);
    if (!notice) return;
    const id = setTimeout(() => setShownNotice(undefined), NOTICE_MS);
    return () => clearTimeout(id);
  }, [notice]);

  return (
    <>
      {shownKey === bannerKey && channelName && (
        <div className="tv-banner">
          {logo}
          <div className="min-w-0">
            <p className="tv-banner-sub">
              {channelName}
              {program && `　${formatRange(program.startAt, program.endAt)}`}
            </p>
            <p className="tv-banner-title">{program?.name ?? ''}</p>
          </div>
        </div>
      )}
      {shownNotice && <p className="tv-notice">{shownNotice}</p>}
    </>
  );
};
