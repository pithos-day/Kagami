import { useQueryClient } from '@tanstack/react-query';
import { lazy, Suspense, useEffect, useMemo, useRef, useState } from 'react';
import { useBroadcasting, useChannels } from '../../api/epgstation/queries.ts';
import {
  reportTvPlayback,
  type Tv,
  type TvCommand,
  type TvDatacast,
  type TvKey,
  type TvPlayback,
  type TvTransport,
} from '../../api/kagami/tvs.ts';
import { t } from '../../i18n/index.ts';
import { hasNoCm } from '../../lib/cmChannel.ts';
import { nextDatacastKey, tvDatacastReport } from '../../lib/tvRemote.ts';
import { ChannelLogo } from '../channels/ChannelLogo.tsx';
import { type DatacastStatus, datacastDisabledReason } from '../datacast/availability.ts';
import type { Remote } from '../datacast/DataBroadcast.tsx';
import { useJikkyo } from '../jikkyo/useJikkyo.ts';
import { useLiveCommentFeed } from '../jikkyo/useLiveCommentFeed.ts';
import { useLiveCm } from '../player/cmMarks.ts';
import type { Media } from '../player/HlsVideo.tsx';
import { LivePlaybackHandle, type PlaybackHandle } from '../player/playbackHandle.tsx';
import { SessionPlayer } from '../player/SessionPlayer.tsx';
import { signalLevel } from '../player/SignalBars.tsx';
import { liveEdge } from '../player/seek.ts';
import type { Signal } from '../player/session.ts';
import { isAtLiveEdge, liveBarRange, type Range, rangesFrom } from '../player/timeline.ts';
import {
  RECONNECT_MS,
  RetryStatus,
  TvBanner,
  TvMedia,
  TvTransportSync,
  useAutoplayBlock,
  useCmUsed,
  useRetry,
  withTransportAge,
} from './tvScreenParts.tsx';
import { useTvQuality } from './useTvStream.ts';

// web-bml とフォントは大きいので、データ放送を出すときだけ読み込む
const DataBroadcast = lazy(() =>
  import('../datacast/DataBroadcast.tsx').then((m) => ({ default: m.DataBroadcast })),
);

/** 再生中の画面。チャンネルの番組を流し、字幕と実況コメントを重ねる */
export const TvScreen = ({ tv, channelId }: { tv: Tv; channelId: number }) => {
  const channels = useChannels();
  const broadcasting = useBroadcasting();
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
  const quality = useTvQuality(tv).value;
  const audio = tv.settings.audio ?? 'main';
  const cmUsed = useCmUsed();
  const cm = useLiveCm(
    quality !== undefined ? { channelId, quality, audio } : undefined,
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
  // 流しているもの。リモコンで画質や音声を選んだときも、セッションを開き直す
  const stream = `${channelId}:${quality}:${audio}`;
  const [streamOfAttempt, setStreamOfAttempt] = useState(stream);
  if (streamOfAttempt !== stream) {
    setStreamOfAttempt(stream);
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
  // biome-ignore lint/correctness/useExhaustiveDependencies: 開き直したとき（attempt）も知らせる。画質と音声は手元の画面が同じ変換を開くのに使う
  useEffect(() => {
    report({ status: 'starting', channelId, quality, audio });
  }, [stream, attempt]);

  const sourceKey = `tv:${stream}:${attempt}`;
  const autoplay = useAutoplayBlock(sourceKey);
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
          source={{ kind: 'live', channelId, audio }}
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
          onAutoplayBlocked={autoplay.onBlocked}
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
              autoplay={autoplay}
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
  const edge = () => liveEdge(video, hls);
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

/**
 * ライブで再生できるいちばん先の放送時刻。最新を見ているときは飛べる先がない
 * （CM の区間は CM の長さの分まで来るので、終わりがまだ来ていないことがある）
 */
const liveReachableEnd = (media: Media, handle: PlaybackHandle | undefined) => {
  const wall = handle?.wallTime();
  const edge = liveEdge(media.video, media.hls);
  if (isAtLiveEdge({ wall, now: Date.now(), currentTime: media.video.currentTime, edge })) {
    return Number.NEGATIVE_INFINITY;
  }
  const ranges = handle?.ranges?.() ?? [];
  return ranges.at(-1)?.to ?? Number.NEGATIVE_INFINITY;
};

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
