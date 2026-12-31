import { useEffect, useMemo, useRef, useState } from 'react';
import { serverClockOffset } from '../../api/kagami/clock.ts';
import type { TvCommand, TvPlayback, TvTransport } from '../../api/kagami/tvs.ts';
import { t } from '../../i18n/index.ts';
import { clamp01 } from '../../lib/clamp.ts';
import { CM_SKIP_MIN_REMAINING_SEC, cmSkipTarget, ScaledVolume } from '../../lib/cmEffect.ts';
import type { Span } from '../../lib/span.ts';
import { formatRange } from '../../lib/time.ts';
import { retryDelay } from '../../lib/tvRemote.ts';
import { nextCommand } from '../../lib/tvTransport.ts';
import { useWatchHistory } from '../history/useWatchHistory.ts';
import { LiveComments } from '../jikkyo/LiveComments.tsx';
import type { JikkyoComment } from '../jikkyo/socket.ts';
import { useCmAutoSkip, useCmEffect } from '../player/cmPlayback.ts';
import type { Media } from '../player/HlsVideo.tsx';
import type { PlaybackHandle } from '../player/playbackHandle.tsx';
import { autoSkipCmSetting, cmDetectionSetting, cmEffectSetting } from '../player/playerPrefs.ts';

/** server とつながらなかったときに、やり直すまでの時間 */
export const RECONNECT_MS = 5000;

/** チャンネルを変えたときに番組の情報を出しておく時間 */
const BANNER_MS = 6000;

/** TV が自分でチャンネルを変えたときの知らせを出しておく時間 */
const NOTICE_MS = 10000;

/**
 * 再生位置を知らせる間隔。リモコンはあいだを見積もるので、再生・一時停止・シークのときのほかはこれで足りる
 * （手元の画面で TV と同じ場面を流すときも、TV の再生の速さはほぼ変わらないので、ずれはたまらない）
 */
const TRANSPORT_REPORT_MS = 5000;

/**
 * 失敗したら retryDelay(failures) 待って開き直す（attempt を増やす）。onRetry は待ったあと、開き直す前に呼ぶ。
 * 再生が始まったら succeeded で失敗の数を戻す
 */
export const useRetry = (onRetry?: () => void) => {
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

/** 流しているもの（stream）が変わったら、描き終える前に onChange を呼ぶ。開き直しの数え直し（useRetry の reset）などに使う */
export const useStreamChange = (stream: string | undefined, onChange: () => void) => {
  const [current, setCurrent] = useState(stream);
  if (current !== stream) {
    setCurrent(stream);
    onChange();
  }
};

/** 開き直すのを待っているあいだの知らせ */
export const RetryStatus = ({ retry }: { retry: ReturnType<typeof useRetry> }) =>
  retry.error !== undefined && (
    <p className="tv-status">
      {t('tv.screen.retrying', { seconds: retryDelay(retry.failures) / 1000 })}
    </p>
  );

/**
 * 音ありの自動再生をブラウザに止められたか。キオスクの Chromium は音ありで自動再生できるようにして起動するので、
 * 普通のブラウザで開いたときだけ止められる。プレイヤーは音を消して再生し（onBlocked）、TvMedia が音を出すボタンを出す。
 * sourceKey（再生し直すたびに変わる）が変わったら戻す
 */
export const useAutoplayBlock = (sourceKey: string) => {
  const [blockedKey, setBlockedKey] = useState<string>();
  return {
    blocked: blockedKey === sourceKey,
    onBlocked: () => setBlockedKey(sourceKey),
    clear: () => setBlockedKey(undefined),
  };
};
type AutoplayBlock = ReturnType<typeof useAutoplayBlock>;

/**
 * 再生が始まってからの処理。音量、視聴履歴、実況コメント、音ありの自動再生が止められたときに音を出すボタン。
 * 再生はプレイヤー（HlsVideo・TvFileVideo）が始める。ここで始めると、ライブが最新から遅れるのを待たずに流れてしまう
 */
export const TvMedia = ({
  media,
  volume,
  comments,
  datacast,
  cm,
  transport,
  onPlaying,
  onEnded,
  autoplay,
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
  /** 音ありの自動再生を止められたか（useAutoplayBlock） */
  autoplay: AutoplayBlock;
  history: Parameters<typeof useWatchHistory>[1];
}) => {
  const { video } = media;
  const onPlayingRef = useRef(onPlaying);
  onPlayingRef.current = onPlaying;
  const onEndedRef = useRef(onEnded);
  onEndedRef.current = onEnded;
  // CM の間は音量に倍率を掛けて下げるので、リモコンの音量は倍率を掛ける前の音量にする
  const sound = media.sound ?? video;
  const scaled = useMemo(() => new ScaledVolume(sound), [sound]);
  useEffect(() => {
    scaled.setUserVolume(clamp01(volume / 100));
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

  useWatchHistory(video, history);

  return (
    <>
      {datacast}
      {transport}
      {cm && <TvCm video={video} scaled={scaled} source={cm} />}
      {comments && <LiveComments media={media} comments={comments} />}
      {autoplay.blocked && (
        <button
          type="button"
          className="tv-status tv-unmute"
          onClick={() => {
            // 副音声を別のファイルで鳴らしているときは、映像の音は消したままにする
            sound.muted = false;
            if (sound !== video && !video.paused) void sound.play().catch(() => {});
            autoplay.clear();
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
export const TvTransportSync = ({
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

/**
 * TV の外観設定で、CM の区間を使うか（「CM 検出」がオンで、CM の自動スキップがオンか、CM の間の音量・明るさを変えている）
 */
export const useCmUsed = () => {
  const detection = cmDetectionSetting.use();
  const autoSkip = autoSkipCmSetting.use();
  const effect = cmEffectSetting.use();
  return detection && (autoSkip || effect.volume !== 100 || effect.brightness !== 100);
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

/** 送る報告の再生位置に、位置を読んでから（takenAt）の時間を入れる。リモコンはこれで今の位置を見積もる */
export const withTransportAge = (playback: TvPlayback, takenAt: number): TvPlayback =>
  playback.transport
    ? {
        ...playback,
        transport: { ...playback.transport, age: Math.max(0, Date.now() - takenAt) },
      }
    : playback;

/** チャンネルや番組が変わったときに、しばらく番組の情報を出す。TV が自分で動いたときの知らせも出す */
export const TvBanner = ({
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
