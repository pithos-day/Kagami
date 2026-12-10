import { useQueryClient } from '@tanstack/react-query';
import { useEffect, useRef, useState } from 'react';
import { useBroadcasting, useChannels } from '../../api/epgstation/queries.ts';
import {
  fetchTvSelf,
  pollTvPairing,
  reportTvPlayback,
  startTvPairing,
  type Tv,
  type TvPairing,
} from '../../api/kagami/tvs.ts';
import { t } from '../../i18n/index.ts';
import { formatRange, formatTime } from '../../lib/time.ts';
import { retryDelay } from '../../lib/tvRemote.ts';
import { useNow } from '../../lib/useNow.ts';
import { ChannelLogo } from '../channels/ChannelLogo.tsx';
import { useWatchHistory } from '../history/useWatchHistory.ts';
import { LiveComments } from '../jikkyo/LiveComments.tsx';
import type { JikkyoComment } from '../jikkyo/socket.ts';
import { useJikkyo } from '../jikkyo/useJikkyo.ts';
import { useLiveCommentFeed } from '../jikkyo/useLiveCommentFeed.ts';
import { useQualities } from '../player/backend.ts';
import type { Media } from '../player/HlsVideo.tsx';
import { SessionPlayer } from '../player/SessionPlayer.tsx';

/** 登録の状態を聞き直す間隔 */
const PAIRING_POLL_MS = 2000;
/** server とつながらなかったときに、やり直すまでの時間 */
const RECONNECT_MS = 5000;
/** チャンネルを変えたときに番組の情報を出しておく時間 */
const BANNER_MS = 6000;
/** TV が自分でチャンネルを変えたときの知らせを出しておく時間 */
const NOTICE_MS = 10000;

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

  return (
    <div className="tv-page">
      {self.status === 'unregistered' && (
        <TvPairingScreen onApproved={() => setGeneration((g) => g + 1)} />
      )}
      {self.status === 'ready' &&
        (self.tv.power && self.tv.channelId ? (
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
  // コメントリストは出さないので、流すときだけ受信する
  const feed = useLiveCommentFeed(
    tv.settings.comments && jikkyo.available ? jikkyo.channel.id : undefined,
  );

  // 失敗したら少し待って開き直す（TV の前で再読み込みする人はいない）
  const [attempt, setAttempt] = useState(0);
  const [failures, setFailures] = useState(0);
  const [error, setError] = useState<string>();
  const [channelOfAttempt, setChannelOfAttempt] = useState(channelId);
  if (channelOfAttempt !== channelId) {
    setChannelOfAttempt(channelId);
    setFailures(0);
    setError(undefined);
  }
  // biome-ignore lint/correctness/useExhaustiveDependencies: 開き直したとき（attempt）も知らせる
  useEffect(() => {
    void reportTvPlayback({ status: 'starting', channelId });
  }, [channelId, attempt]);
  useEffect(() => {
    if (error === undefined) return;
    const id = setTimeout(() => {
      setError(undefined);
      setAttempt((a) => a + 1);
    }, retryDelay(failures));
    return () => clearTimeout(id);
  }, [error, failures]);

  const quality = qualities.defaultName;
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
          onError={(e) => {
            setError(e.message);
            setFailures((f) => f + 1);
            void reportTvPlayback({ status: 'error', error: e.message, channelId });
          }}
          renderControls={(media) => (
            <TvMedia
              media={media}
              volume={tv.settings.volume}
              comments={feed?.comments}
              onPlaying={() => {
                setFailures(0);
                void reportTvPlayback({ status: 'playing', channelId });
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
      {error !== undefined && (
        <p className="tv-status">
          {t('tv.screen.retrying', { seconds: retryDelay(failures) / 1000 })}
        </p>
      )}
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

/** 再生が始まってからの処理。音量、視聴履歴、実況コメント、音ありの自動再生が止められたときの対処 */
const TvMedia = ({
  media,
  volume,
  comments,
  onPlaying,
  history,
}: {
  media: Media;
  volume: number;
  comments: JikkyoComment[] | undefined;
  onPlaying: () => void;
  history: Parameters<typeof useWatchHistory>[1];
}) => {
  const { video } = media;
  const onPlayingRef = useRef(onPlaying);
  onPlayingRef.current = onPlaying;
  const [autoplayBlocked, setAutoplayBlocked] = useState(false);

  useEffect(() => {
    (media.sound ?? video).volume = Math.min(1, Math.max(0, volume / 100));
  }, [media, video, volume]);

  useEffect(() => {
    const handler = () => onPlayingRef.current();
    video.addEventListener('playing', handler, { once: true });
    return () => video.removeEventListener('playing', handler);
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
