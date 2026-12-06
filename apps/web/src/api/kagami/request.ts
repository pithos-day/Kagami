import { queryClient } from '../../queryClient.ts';

/** Kagami の server の API を呼ぶ共通の処理 */

export const authKey = ['auth'] as const;

/** どの API でも 401 が返ったらログイン状態を取り直し、ログイン画面に戻す */
export const onUnauthorized = () => {
  void queryClient.invalidateQueries({ queryKey: authKey });
};

export const request = async <T>(path: string, init: RequestInit = {}): Promise<T> => {
  const response = await fetch(path, {
    ...init,
    headers: typeof init.body === 'string' ? { 'Content-Type': 'application/json' } : undefined,
  });
  if (response.status === 401 && !path.startsWith('/api/auth/')) onUnauthorized();
  if (response.status === 204) return undefined as T;
  const body = (await response.json().catch(() => ({}))) as { error?: string };
  if (!response.ok) throw new Error(body.error ?? `${response.status} ${response.statusText}`);
  return body as T;
};

export const json = (method: string, body: unknown): RequestInit => ({
  method,
  body: JSON.stringify(body),
});
