import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { startTranscoderSession } from './transcoderSession.ts';

const json = (body: unknown, status = 200) =>
  new Response(JSON.stringify(body), { status, headers: { 'Content-Type': 'application/json' } });

const created = {
  sessionId: 's1',
  playlistUrl: '/api/play/sessions/s1/hls/index.m3u8',
  status: 'starting',
};

describe('startTranscoderSession', () => {
  const calls: { method: string; url: string }[] = [];

  beforeEach(() => {
    calls.length = 0;
    vi.stubGlobal('window', { addEventListener: vi.fn(), removeEventListener: vi.fn() });
  });
  afterEach(() => {
    vi.unstubAllGlobals();
  });

  it('作成中に中断されても、作成されたセッションを消す', async () => {
    const controller = new AbortController();
    vi.stubGlobal(
      'fetch',
      vi.fn(async (url: string, init: RequestInit = {}) => {
        const method = init.method ?? 'GET';
        calls.push({ method, url });
        if (method === 'POST' && url.endsWith('/sessions')) {
          // 応答が返る前に画面を離れた
          controller.abort();
          // 本物の fetch と同じく、signal を渡されていたらここで失敗する
          init.signal?.throwIfAborted();
          return json(created, 201);
        }
        return new Response(null, { status: 204 });
      }),
    );

    await expect(
      startTranscoderSession({
        source: { kind: 'live', channelId: 1, audio: 'main' },
        quality: '720p',
        signal: controller.signal,
        onFailure: () => {},
      }),
    ).rejects.toThrow();
    expect(calls).toContainEqual({ method: 'DELETE', url: '/api/play/sessions/s1' });
  });

  it('準備ができたら再生用の URL を返す', async () => {
    vi.stubGlobal(
      'fetch',
      vi.fn(async (url: string, init: RequestInit = {}) => {
        calls.push({ method: init.method ?? 'GET', url });
        return json({ ...created, status: url.endsWith('/heartbeat') ? 'ready' : 'starting' });
      }),
    );

    const session = await startTranscoderSession({
      source: { kind: 'live', channelId: 1, audio: 'main' },
      quality: '720p',
      signal: new AbortController().signal,
      onFailure: () => {},
    });
    expect(session.playlistUrl).toBe(created.playlistUrl);
    await session.stop();
    expect(calls.at(-1)).toEqual({ method: 'DELETE', url: '/api/play/sessions/s1' });
  });
});
