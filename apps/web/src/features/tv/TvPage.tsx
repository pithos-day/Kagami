import { useEffect, useRef, useState } from 'react';
import {
  fetchTvSelf,
  pollTvPairing,
  startTvPairing,
  type Tv,
  type TvPairing,
} from '../../api/kagami/tvs.ts';
import { t } from '../../i18n/index.ts';
import { reloadWhenReachable, useLoadFailure } from '../../lib/loadFailure.ts';
import { formatTime } from '../../lib/time.ts';
import { useNow } from '../../lib/useNow.ts';
import { TvRecordedScreen } from './TvRecordedScreen.tsx';
import { TvScreen } from './TvScreen.tsx';
import { useApplyTvPreferences } from './tvPreferences.ts';
import { RECONNECT_MS } from './tvScreenParts.tsx';

/** 登録の状態を聞き直す間隔 */
const PAIRING_POLL_MS = 2000;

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

/** Kagami が更新されるなどしてファイルを読み込めなかったら、TV には操作する人がいないので自分で再読み込みする */
const useReloadOnLoadFailure = () => {
  const failure = useLoadFailure();
  useEffect(() => (failure ? reloadWhenReachable(RECONNECT_MS) : undefined), [failure]);
};

/**
 * テレビにつないだ端末（ラズパイの Chromium など）で全画面に開く視聴用ページ。
 * ログインせずに開き、管理者がコードで登録すると、スマホからの操作で再生する
 */
export const TvPage = () => {
  const [generation, setGeneration] = useState(0);
  const self = useTvSelf(generation);
  useReloadOnLoadFailure();
  useApplyTvPreferences(self.status === 'ready' ? self.tv.preferences : undefined);

  return (
    <div className="tv-page">
      {self.status === 'unregistered' && (
        <TvPairingScreen onApproved={() => setGeneration((g) => g + 1)} />
      )}
      {self.status === 'ready' && <TvContent tv={self.tv} />}
      {self.status === 'ready' && !self.online && (
        <p className="tv-offline">{t('tv.screen.reconnecting')}</p>
      )}
    </div>
  );
};

/** オンなら流すもの（録画かチャンネル）、そうでなければ待機の画面 */
const TvContent = ({ tv }: { tv: Tv }) => {
  if (tv.power && tv.recorded) {
    return (
      // 同じ録画を選び直したとき（requestedAt）も開き直す
      <TvRecordedScreen
        key={`${tv.recorded.id}:${tv.recorded.videoFileId}:${tv.recorded.requestedAt}`}
        tv={tv}
        recorded={tv.recorded}
      />
    );
  }
  if (tv.power && tv.channelId) return <TvScreen tv={tv} channelId={tv.channelId} />;
  return <TvStandby tv={tv} />;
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
