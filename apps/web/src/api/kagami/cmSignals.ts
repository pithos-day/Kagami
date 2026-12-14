import { useQuery } from '@tanstack/react-query';
import { request } from './request.ts';

/** 録画ファイルの CM の手がかり（試験的な機能）。時刻はファイルの先頭からの秒数 */
export type RecordedCmSignals =
  | { state: 'pending' | 'recording' }
  | { state: 'failed'; error: string }
  | {
      state: 'ready';
      silences: [number, number][];
      cuts: number[];
      /** 1 秒ごとの、局ロゴと合う度合い（i 番目が i 秒）。ロゴが見つからなければ空。前の transcoder は返さない */
      logo?: number[];
      /** 1 秒ごとの、局のウォーターマークと合う度合い。局の型がなければ空。前の transcoder は返さない */
      watermark?: number[];
    };

/**
 * ライブで見た区間の CM の区間（試験的な機能）。集めた CM の音の指紋で見つける。時刻は放送時刻（Unix ミリ秒）。
 * covered は照らし合わせを終えた区間、pending はまだ照らし合わせていない区間があるか
 */
export type LiveCmRanges = {
  ranges: [number, number][];
  covered: [number, number][];
  pending: boolean;
};

/** ライブを照らし合わせている途中なら、この間隔で聞き直す */
const PENDING_INTERVAL = 5000;
/** 録画の CM をまだ検出していなければ、この間隔で聞き直す（CM を集めるときに検出するので急がない） */
const RECORDED_PENDING_INTERVAL = 30 * 1000;
/** 録画中なら、終わるまでこの間隔で聞き直す */
const RECORDING_INTERVAL = 60 * 1000;
/**
 * ライブは見ている間にセグメントが増えるので、照らし合わせ終えてもこの間隔で聞き直す（流れ始めた CM を早く出す）。
 * CM は流れ始めてから 3〜4 秒で見つかる。聞き直すまでの待ちもプレイヤーが CM に着くまでに間に合わせる必要があるので、
 * 短くする（問い合わせは覚えておいた指紋を引くだけで軽い）
 */
const LIVE_INTERVAL = 1000;

/**
 * 録画の videoFileId のファイルの手がかり。enabled でなければ聞かない（CM の流れないチャンネル）。
 * まだ検出していなければ pending（CM を集めるときに検出するので、しばらくかかる）
 */
export const useRecordedCmSignals = (
  recordedId: number,
  videoFileId: number | undefined,
  enabled: boolean,
) =>
  useQuery({
    queryKey: ['cmSignals', 'recorded', recordedId, videoFileId],
    queryFn: () =>
      request<RecordedCmSignals>(
        `/api/kagami/recorded/${recordedId}/cm-signals?videoFileId=${videoFileId}`,
      ),
    enabled: enabled && videoFileId !== undefined,
    staleTime: 10 * 60 * 1000,
    refetchInterval: (query) => {
      const state = query.state.data?.state;
      if (state === 'pending') return RECORDED_PENDING_INTERVAL;
      if (state === 'recording') return RECORDING_INTERVAL;
      return false;
    },
  });

/** ライブのチャンネル・画質・音声の、直近 spanMs（巻き戻せる範囲）の CM の区間。見た区間だけが照らし合わされる */
export const useLiveCmRanges = (
  live: { channelId: number; quality: string; audio: string } | undefined,
  spanMs: number,
  enabled: boolean,
) =>
  useQuery({
    queryKey: ['liveCm', live?.channelId, live?.quality, live?.audio],
    queryFn: () => {
      if (!live) throw new Error('チャンネルがありません');
      const now = Date.now();
      const params = new URLSearchParams({
        quality: live.quality,
        audio: live.audio,
        from: String(now - spanMs),
        to: String(now),
      });
      return request<LiveCmRanges>(`/api/kagami/live/${live.channelId}/cm?${params}`);
    },
    enabled: enabled && live !== undefined,
    refetchInterval: (query) => (query.state.data?.pending ? PENDING_INTERVAL : LIVE_INTERVAL),
  });
