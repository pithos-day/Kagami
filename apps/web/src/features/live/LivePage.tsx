import { useRef, useState } from 'react';
import { useParams } from 'react-router';
import { useBroadcasting, useChannels, useRecentPrograms } from '../../api/epgstation/queries.ts';
import { channelLogoUrl } from '../../api/epgstation/urls.ts';
import type { Clip } from '../../api/kagami/clips.ts';
import { t } from '../../i18n/index.ts';
import { hasNoCm } from '../../lib/cmChannel.ts';
import type { Span } from '../../lib/span.ts';
import { formatRange } from '../../lib/time.ts';
import { useElementHeight } from '../../lib/useElementHeight.ts';
import { ChannelLogo } from '../channels/ChannelLogo.tsx';
import { OnAirList } from '../channels/OnAirList.tsx';
import { ClipCreatedNotice, leaveFullscreen, MuteWhile, useClipParam } from '../clips/clipHost.tsx';
import { LiveClipEditor } from '../clips/clipSources.tsx';
import { useDataBroadcast } from '../datacast/useDataBroadcast.tsx';
import { CommentList } from '../jikkyo/CommentList.tsx';
import { commentsControl } from '../jikkyo/commentsControl.ts';
import { LiveComments } from '../jikkyo/LiveComments.tsx';
import { useCommentsSetting } from '../jikkyo/useCommentsSetting.ts';
import { useJikkyo } from '../jikkyo/useJikkyo.ts';
import { useLiveCommentFeed } from '../jikkyo/useLiveCommentFeed.ts';
import { useQualities } from '../player/backend.ts';
import { useLiveCm } from '../player/cmMarks.ts';
import { PlayerControls, type Timeline } from '../player/PlayerControls.tsx';
import { LivePlaybackHandle, type PlaybackHandle } from '../player/playbackHandle.tsx';
import { cmDetectionSetting } from '../player/playerPrefs.ts';
import { SessionPlayer } from '../player/SessionPlayer.tsx';
import { SignalBars } from '../player/SignalBars.tsx';
import type { AudioTrack, PlaybackSource, Signal } from '../player/session.ts';
import { chaseWallTime, programAt, TIMESHIFT_SPAN_MS } from '../player/timeline.ts';
import { useCaptionsSetting } from '../player/useCaptionsSetting.ts';
import { useLiveRecording } from './liveRecording.ts';
import { RawSavablePrograms } from './RawSavablePrograms.tsx';
import { TunerStatus } from './TunerStatus.tsx';

/** CM の区間がまだないとき（描き直しのたびに別の配列にしない） */
const NO_SPANS: readonly Span[] = [];

/** 録画から再生しているときの、録画のファイルと再生を始めた位置（秒） */
type Chase = { channelId: number; videoFileId: number; from: number; position: number };

/** 録画から再生しているなら録画を、そうでなければライブを再生する */
const playbackSource = (
  chase: Chase | undefined,
  channelId: number | undefined,
  audio: AudioTrack,
): PlaybackSource | undefined => {
  if (chase) {
    return {
      kind: 'recorded',
      videoFileId: chase.videoFileId,
      position: chase.position,
      audio,
      follow: true,
    };
  }
  if (channelId === undefined) return undefined;
  return { kind: 'live', channelId, audio };
};

/**
 * ライブ視聴。右側（狭い画面では下）に、いま放送中のほかのチャンネルを並べる。
 * 見ているチャンネルを録画していれば、見始める前の区間へ戻ったときは録画中のファイルから再生する
 */
export const LivePage = () => {
  const params = useParams();
  const channels = useChannels();
  const broadcasting = useBroadcasting();
  const qualities = useQualities();
  const [selected, setSelected] = useState<string>();
  const quality = selected ?? qualities.defaultName;
  const [captions, setCaptions] = useCaptionsSetting();
  const [comments, setComments] = useCommentsSetting();
  const dataBroadcast = useDataBroadcast();
  // データ放送のリモコンを置く場所（横の列）。リモコンはセッションの URL を使うので、操作部と一緒に作ってここへ出す
  const [remoteSlot, setRemoteSlot] = useState<HTMLDivElement | null>(null);
  const playerRef = useRef<HTMLDivElement>(null);
  const [audio, setAudio] = useState<AudioTrack>('main');
  const [signal, setSignal] = useState<{ key: string; value: Signal }>();
  const [chase, setChase] = useState<Chase>();
  // 録画から再生しているときの、録画の先頭からの再生位置（秒）。画質や音声を変えたらここから再生し直す
  const currentPositionRef = useRef(0);

  const channelId =
    params.channelId === undefined ? channels.data?.[0]?.id : Number(params.channelId);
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
  const jikkyoId = jikkyo.available ? jikkyo.channel.id : undefined;
  // 実況コメントは、流していなくてもコメントリストのために受信する
  const feed = useLiveCommentFeed(jikkyoId);
  // コメントリストから再生位置を読んだり、押した時間へ動いたりするためのもの
  const playbackRef = useRef<PlaybackHandle>(undefined);
  // コメントリストを開いたときの高さをプレイヤーにそろえる
  const [playerBoxRef, playerHeight] = useElementHeight();
  const recording = useLiveRecording(channelId);
  const recent = useRecentPrograms(channelId, Date.now() - TIMESHIFT_SPAN_MS);
  // チャンネルを変えたら録画からの再生をやめる（戻ってきたときもライブから見る）
  const [chaseChannel, setChaseChannel] = useState(channelId);
  if (chaseChannel !== channelId) {
    setChaseChannel(channelId);
    setChase(undefined);
  }
  const activeChase = chase?.channelId === channelId ? chase : undefined;
  /** 巻き戻しに使う録画（録画から再生しているならその録画、そうでなければ録画中のファイル） */
  const rewindSource = activeChase ?? recording;
  const source = playbackSource(activeChase, channelId, audio);
  const sourceKey = activeChase
    ? `chase:${activeChase.videoFileId}:${activeChase.position}:${audio}`
    : `live:${channelId}:${audio}`;
  /** 録画から再生していれば、いまの位置から再生し直す（画質や音声を変えたとき） */
  const restartChase = () => setChase((c) => c && { ...c, position: currentPositionRef.current });
  // クリップのエディタ（押した位置の放送時刻）。録画から再生しているあいだは巻き戻し用のセグメントがないので作れない
  const clipParam = useClipParam();
  const clipAnchor =
    clipParam.anchor !== undefined && clipParam.anchor > Date.now() - TIMESHIFT_SPAN_MS
      ? clipParam.anchor
      : undefined;
  const [createdClip, setCreatedClip] = useState<Clip>();
  const clipDisabledReason = activeChase ? t('clip.unavailable.recording') : undefined;
  // エディタは開いたときに見ていた画質・音声のセグメントを見る（リロードしても同じものを使う）
  const clipQuality = clipParam.extra('quality') ?? quality;
  const clipAudio: AudioTrack = clipParam.extra('audio') === 'sub' ? 'sub' : 'main';
  // エディタを出すときだけ、番組の音を消す
  const clipEditorOpen =
    clipAnchor !== undefined &&
    channelId !== undefined &&
    clipQuality !== undefined &&
    !activeChase;
  // CM の区間。いま見ている画質・音声の巻き戻し用のセグメントを解析する。NHK と「CM 検出」がオフのときは頼まない
  const noCm = hasNoCm(channel);
  const cmDetectionOn = cmDetectionSetting.use();
  const cm = useLiveCm(
    channelId !== undefined && quality !== undefined ? { channelId, quality, audio } : undefined,
    noCm || !cmDetectionOn,
  );
  const clipProgramName = (at: number) =>
    programAt([...(recent.data ?? []), ...(program ? [program] : [])], at)?.name ??
    program?.name ??
    channel?.name ??
    '';

  return (
    // スマホではプレイヤーを余白なしでヘッダーの下に固定し、下の番組情報や放送中の一覧だけスクロールする
    <section className="mx-auto grid max-w-[96rem] gap-6 p-4 max-sm:grid-cols-[minmax(0,1fr)] max-sm:gap-4 max-sm:p-0 max-sm:pb-4 lg:grid-cols-[minmax(0,1fr)_29rem]">
      {/* スマホでは列の囲みをなくし、プレイヤーがページの最後まで上に固定されるようにする。
          囲みの min-w-0 もなくなるので、列を minmax(0,1fr) にして長い番組名などで列（とプレイヤー）が広がらないようにする */}
      <div className="flex min-w-0 flex-col gap-4 max-sm:contents">
        <div className="live-player" ref={playerBoxRef}>
          {channelId !== undefined && source && quality !== undefined && (
            <SessionPlayer
              key={channelId}
              source={source}
              sourceKey={sourceKey}
              quality={quality}
              captions={captions}
              onSignal={(value) => setSignal({ key: sourceKey, value })}
              onTimeUpdate={(position) => {
                currentPositionRef.current = position;
              }}
              // 録画から再生できなくなったら（録画を消したなど）、ライブに戻る
              onError={() => setChase(undefined)}
              ref={playerRef}
              renderControls={(media, startPosition, datacastUrl) => {
                const datacast = dataBroadcast(datacastUrl, program?.id);
                const timeline: Extract<Timeline, { kind: 'live' }> = {
                  kind: 'live',
                  programStart: program?.startAt,
                  programEnd: program?.endAt,
                  programs: recent.data,
                  preview: { channelId, quality, audio },
                  recording: rewindSource && {
                    from: rewindSource.from,
                    videoFileId: rewindSource.videoFileId,
                    offset: activeChase ? startPosition : undefined,
                    onSeek: (position) => {
                      currentPositionRef.current = position;
                      setChase({
                        channelId,
                        videoFileId: rewindSource.videoFileId,
                        from: rewindSource.from,
                        position,
                      });
                    },
                    onLive: () => setChase(undefined),
                  },
                };
                return (
                  <>
                    {datacast.layer(media.video, media.sound ?? media.video)}
                    {datacast.remote(remoteSlot)}
                    {comments && feed && (
                      <LiveComments
                        key={jikkyoId}
                        media={media}
                        comments={feed.comments}
                        wallTime={
                          activeChase
                            ? () =>
                                chaseWallTime(
                                  { from: activeChase.from, offset: startPosition },
                                  media.video.currentTime,
                                )
                            : undefined
                        }
                      />
                    )}
                    <LivePlaybackHandle media={media} timeline={timeline} handle={playbackRef} />
                    <MuteWhile media={media} active={clipEditorOpen} />
                    <PlayerControls
                      media={media}
                      timeline={timeline}
                      fullscreenTarget={playerRef}
                      // CM の流れるチャンネルでは、区間がまだなくても渡す（設定メニューに「CM 検出」を出す）
                      cm={noCm ? undefined : (cm ?? NO_SPANS)}
                      info={
                        program && {
                          title: program.name,
                          artist: channel?.name,
                          artwork: channel?.hasLogoData ? channelLogoUrl(channel.id) : undefined,
                        }
                      }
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
                      captions={{ value: captions, onChange: setCaptions }}
                      comments={commentsControl(comments, setComments, jikkyo)}
                      dataBroadcastKey={datacast.onKey}
                      clip={{
                        onStart: () => {
                          leaveFullscreen();
                          setCreatedClip(undefined);
                          clipParam.open(playbackRef.current?.wallTime() ?? Date.now(), {
                            quality,
                            audio,
                          });
                          return undefined;
                        },
                        disabledReason: clipDisabledReason,
                      }}
                      audio={{
                        value: audio,
                        onChange: (next) => {
                          restartChase();
                          setAudio(next);
                        },
                      }}
                      quality={{
                        names: qualities.names,
                        value: quality,
                        onChange: (next) => {
                          restartChase();
                          setSelected(next);
                        },
                      }}
                    />
                  </>
                );
              }}
            />
          )}
        </div>

        {createdClip && (
          <ClipCreatedNotice clip={createdClip} onClose={() => setCreatedClip(undefined)} />
        )}
        {clipEditorOpen &&
          clipAnchor !== undefined &&
          channelId !== undefined &&
          clipQuality !== undefined && (
            <LiveClipEditor
              key={clipAnchor}
              channelId={channelId}
              quality={clipQuality}
              audio={clipAudio}
              programName={clipProgramName(clipAnchor)}
              jikkyoId={jikkyoId}
              anchor={clipAnchor}
              onClose={clipParam.close}
              onCreated={(clip) => {
                clipParam.close();
                setCreatedClip(clip);
              }}
            />
          )}

        {/* 受信状況は番組名の長さで位置が変わらないよう、右端に固定する */}
        <div className="flex items-start gap-3 max-sm:px-4">
          {channel && (
            <ChannelLogo channelId={channel.id} name={channel.name} hasLogo={channel.hasLogoData} />
          )}
          <div className="min-w-0 flex-1">
            <p className="text-sm text-muted-foreground">
              {channel?.name}
              {program && `　${formatRange(program.startAt, program.endAt)}`}
            </p>
            <h1 className="text-xl font-bold">{program?.name ?? ''}</h1>
          </div>
          <div className="shrink-0 pt-1">
            <SignalBars signal={signal?.key === sourceKey ? signal.value : undefined} />
          </div>
        </div>
        <div className="max-sm:px-4">
          <TunerStatus />
        </div>
        {program?.description && (
          <p className="whitespace-pre-wrap max-sm:px-4">{program.description}</p>
        )}
        {channelId !== undefined && (
          <RawSavablePrograms channelId={channelId} channelName={channel?.name ?? ''} />
        )}
      </div>

      {/* スマホでは番組情報の下に、コメントリスト・放送中の一覧の順に並ぶ */}
      <aside className="min-w-0 max-sm:px-4">
        {/* データ放送のリモコン。空のときに余白を作らないよう、中身があるときだけ下をあける */}
        <div ref={setRemoteSlot} className="has-[>*]:mb-4" />
        {feed && (
          <div className="mb-4">
            <CommentList
              feed={feed}
              programStart={program?.startAt}
              handle={playbackRef}
              live
              height={playerHeight || undefined}
            />
          </div>
        )}
        <h2 className="mb-2 text-base font-bold">{t('live.onAir')}</h2>
        <OnAirList currentChannelId={channelId} />
      </aside>
    </section>
  );
};
