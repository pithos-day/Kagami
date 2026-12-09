import { t } from '../../i18n/index.ts';
import { MINUTE_MS } from '../../lib/time.ts';
import {
  type PlaybackSession,
  type Signal,
  type StartSession,
  sleep,
  stopOnPageHide,
} from './session.ts';

const BASE = '/api/play';
/** transcoder は 30 秒 heartbeat が来ないとセッションを終える。受信状況の表示もこの間隔で更新する */
const HEARTBEAT_MS = 5 * 1000;
const READY_POLL_MS = 500;
const READY_TIMEOUT_MS = MINUTE_MS;

type SessionResponse = {
  sessionId: string;
  playlistUrl: string;
  status: 'starting' | 'ready' | 'error';
  error?: string;
  startPosition?: number;
  signal?: Signal;
};

const request = async (path: string, init: RequestInit = {}): Promise<SessionResponse> => {
  const response = await fetch(`${BASE}${path}`, {
    ...init,
    headers: { 'Content-Type': 'application/json' },
  });
  const body = (await response.json().catch(() => ({}))) as Partial<SessionResponse>;
  if (!response.ok) throw new Error(body.error ?? `transcoder: ${response.status}`);
  return body as SessionResponse;
};

const heartbeat = (id: string, signal?: AbortSignal) =>
  request(`/sessions/${id}/heartbeat`, { method: 'POST', signal });

export const startTranscoderSession: StartSession = async ({
  source,
  quality,
  signal,
  onFailure,
  onSignal,
}) => {
  // 作成は中断しない。途中で止めると ID が分からず、時間切れまでチューナーを占有してしまう。
  // 中断されていたら、作成が終わってから下の待機ですぐに止める
  const created = await request('/sessions', {
    method: 'POST',
    body: JSON.stringify({ source, quality }),
  });
  const id = created.sessionId;
  const removePageHide = stopOnPageHide(`${BASE}/sessions/${id}`);
  let timer: ReturnType<typeof setInterval> | undefined;

  const session: PlaybackSession = {
    playlistUrl: created.playlistUrl,
    startPosition: 0,
    datacastUrl: source.kind === 'live' ? `${BASE}/sessions/${id}/datacast` : undefined,
    stop: async () => {
      clearInterval(timer);
      removePageHide();
      await fetch(`${BASE}/sessions/${id}`, { method: 'DELETE' }).catch(() => {});
    },
  };

  try {
    // 準備を待つ間の heartbeat がそのまま延長にもなる
    signal.throwIfAborted();
    let state = created;
    const deadline = Date.now() + READY_TIMEOUT_MS;
    while (state.status === 'starting') {
      if (Date.now() > deadline) throw new Error(t('player.transcode.timeout'));
      await sleep(READY_POLL_MS, signal);
      state = await heartbeat(id, signal);
      // 受信が悪いと準備が終わらないので、待っている間も受信状況を知らせる
      if (state.signal) onSignal?.(state.signal);
    }
    if (state.status === 'error') throw new Error(state.error ?? t('player.transcode.failed'));
    session.startPosition = state.startPosition ?? 0;
  } catch (error) {
    await session.stop();
    throw error;
  }

  timer = setInterval(() => {
    heartbeat(id).then(
      (state) => {
        if (state.signal) onSignal?.(state.signal);
        if (state.status === 'error') {
          clearInterval(timer);
          onFailure(new Error(state.error ?? t('player.transcode.stopped')));
        }
      },
      (error: unknown) => {
        clearInterval(timer);
        onFailure(error instanceof Error ? error : new Error(String(error)));
      },
    );
  }, HEARTBEAT_MS);

  return session;
};
