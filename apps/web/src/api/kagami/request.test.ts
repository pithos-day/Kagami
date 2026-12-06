import { afterEach, describe, expect, it, vi } from 'vitest';
import { json, request } from './request.ts';

/** fetch を差し替えて request を呼び、送られた headers を返す */
const sentHeaders = async (init: RequestInit) => {
  const fetchMock = vi.fn(
    async (_path: string, _init: RequestInit) => new Response(null, { status: 204 }),
  );
  vi.stubGlobal('fetch', fetchMock);
  await request('/api/test', init);
  return new Headers(fetchMock.mock.calls[0]?.[1].headers);
};

afterEach(() => {
  vi.unstubAllGlobals();
});

describe('request', () => {
  it('文字列の本文には Content-Type: application/json を付ける', async () => {
    const headers = await sentHeaders(json('POST', { a: 1 }));
    expect(headers.get('Content-Type')).toBe('application/json');
  });

  it('呼び出し側の headers を残す', async () => {
    const headers = await sentHeaders({ ...json('POST', {}), headers: { 'X-Test': '1' } });
    expect(headers.get('X-Test')).toBe('1');
    expect(headers.get('Content-Type')).toBe('application/json');
  });

  it('呼び出し側が Content-Type を指定したらそれを優先する', async () => {
    const headers = await sentHeaders({
      method: 'PUT',
      body: 'raw',
      headers: { 'Content-Type': 'text/plain' },
    });
    expect(headers.get('Content-Type')).toBe('text/plain');
  });

  it('本文が文字列でなければ Content-Type を付けない', async () => {
    const headers = await sentHeaders({ method: 'PUT', body: new Blob(['x']) });
    expect(headers.has('Content-Type')).toBe(false);
  });
});
