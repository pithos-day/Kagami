import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import { queryClient } from '../../queryClient.ts';

/** Kagami の server の API（ログイン・ユーザー・予約者・チューナーの使用状況） */

export type Role = 'admin' | 'user';
export type User = { id: string; name: string; role: Role; createdAt: string };
type AuthStatus = { setupRequired: boolean; user?: User };

const authKey = ['auth'] as const;
const usersKey = ['users'] as const;

/** どの API でも 401 が返ったらログイン状態を取り直し、ログイン画面に戻す */
export const onUnauthorized = () => {
  void queryClient.invalidateQueries({ queryKey: authKey });
};

const request = async <T>(path: string, init: RequestInit = {}): Promise<T> => {
  const response = await fetch(path, {
    ...init,
    headers: init.body ? { 'Content-Type': 'application/json' } : undefined,
  });
  if (response.status === 401 && !path.startsWith('/api/auth/')) onUnauthorized();
  if (response.status === 204) return undefined as T;
  const body = (await response.json().catch(() => ({}))) as { error?: string };
  if (!response.ok) throw new Error(body.error ?? `${response.status} ${response.statusText}`);
  return body as T;
};

const json = (method: string, body: unknown): RequestInit => ({
  method,
  body: JSON.stringify(body),
});

export const useAuthStatus = () =>
  useQuery({
    queryKey: authKey,
    queryFn: () => request<AuthStatus>('/api/auth/status'),
    staleTime: Number.POSITIVE_INFINITY,
    refetchOnWindowFocus: true,
  });

/** ログイン・初期設定・ログアウトのあとは、画面のデータを全部取り直す */
const useAuthMutation = <V>(fn: (vars: V) => Promise<unknown>) => {
  const client = useQueryClient();
  return useMutation({
    mutationFn: fn,
    onSuccess: async () => {
      client.removeQueries({ predicate: (q) => q.queryKey[0] !== authKey[0] });
      await client.invalidateQueries({ queryKey: authKey });
    },
  });
};

type Credentials = { name: string; password: string };

export const useLogin = () =>
  useAuthMutation((c: Credentials) => request('/api/auth/login', json('POST', c)));

export const useSetup = () =>
  useAuthMutation((c: Credentials) => request('/api/auth/setup', json('POST', c)));

export const useLogout = () =>
  useAuthMutation(() => request('/api/auth/logout', { method: 'POST' }));

export const useChangePassword = () =>
  useMutation({
    mutationFn: (body: { currentPassword: string; newPassword: string }) =>
      request('/api/auth/password', json('PUT', body)),
  });

export const useUsers = () =>
  useQuery({ queryKey: usersKey, queryFn: () => request<User[]>('/api/users') });

const useUsersMutation = <V>(fn: (vars: V) => Promise<unknown>) => {
  const client = useQueryClient();
  return useMutation({
    mutationFn: fn,
    onSettled: () => client.invalidateQueries({ queryKey: usersKey }),
  });
};

export const useCreateUser = () =>
  useUsersMutation((body: Credentials & { role: Role }) =>
    request('/api/users', json('POST', body)),
  );

export const useUpdateUser = () =>
  useUsersMutation(({ id, ...body }: { id: string; role?: Role; password?: string }) =>
    request(`/api/users/${id}`, json('PUT', body)),
  );

export const useDeleteUser = () =>
  useUsersMutation((id: string) => request(`/api/users/${id}`, { method: 'DELETE' }));

/** 予約とルールを作った人の名前（ID → 名前。削除されたユーザーは空文字） */
type Owners = { reserves: Record<string, string>; rules: Record<string, string> };

export const useOwners = () =>
  useQuery({
    queryKey: ['owners'],
    queryFn: () => request<Owners>('/api/kagami/owners'),
  });

/** 予約した人の名前。ルールの予約はルールを作った人。Kagami を通さずに作られたものは undefined */
export const reserveOwner = (
  owners: Owners | undefined,
  reserve: { id: number; ruleId?: number },
): string | undefined => {
  const name =
    owners?.reserves[reserve.id] ??
    (reserve.ruleId !== undefined ? owners?.rules[reserve.ruleId] : undefined);
  if (name === undefined) return undefined;
  return name === '' ? '削除されたユーザー' : name;
};

/** チューナーを今使っている視聴と録画 */
type TunerStatus = {
  viewers: { name: string; channelId: number }[];
  recordings: { name: string; channelId: number; endAt: number }[];
};

export const useTunerStatus = () =>
  useQuery({
    queryKey: ['tuner'],
    queryFn: () => request<TunerStatus>('/api/kagami/tuner'),
    refetchInterval: 10 * 1000,
  });
