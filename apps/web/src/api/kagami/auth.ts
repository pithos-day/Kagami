import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import { syncPush } from './push.ts';
import { authKey, json, request } from './request.ts';

/** Kagami の server の API（ログイン・初期設定・パスワード・プロフィール・アイコン） */

export type Role = 'admin' | 'user';
export type User = {
  id: string;
  /** ログインに使う名前 */
  name: string;
  /** 画面に出す名前（未設定ならログイン名） */
  displayName: string;
  /** アイコンの更新時刻。0 ならアイコン未設定 */
  avatarVersion: number;
  role: Role;
  createdAt: string;
};
/** ほかのユーザーにも見える情報 */
export type Person = Pick<User, 'id' | 'displayName' | 'avatarVersion'>;
export type AuthStatus = { setupRequired: boolean; user?: User };

export const usersKey = ['users'] as const;
const peopleKey = ['people'] as const;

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

export type Credentials = { name: string; password: string };

export const useLogin = () =>
  useAuthMutation((c: Credentials) => request('/api/auth/login', json('POST', c)));

export const useSetup = () =>
  useAuthMutation((c: Credentials) => request('/api/auth/setup', json('POST', c)));

export const useLogout = () =>
  useAuthMutation(() => request('/api/auth/logout', { method: 'POST' }));

export const useChangePassword = () => {
  const client = useQueryClient();
  return useMutation({
    mutationFn: (body: { currentPassword: string; newPassword: string }) =>
      request('/api/auth/password', json('PUT', body)),
    // server はほかの端末のログインと一緒に通知の登録も全部消すので、この端末の分は入れ直す
    onSuccess: () => {
      const user = client.getQueryData<AuthStatus>(authKey)?.user;
      if (user) syncPush(user.id).catch(() => {});
    },
  });
};

/** 自分の表示名・アイコンを変えたら、ログイン中のユーザーと一覧を更新する */
const useProfileMutation = <V>(fn: (vars: V) => Promise<{ user: User }>) => {
  const client = useQueryClient();
  return useMutation({
    mutationFn: fn,
    onSuccess: ({ user }) => {
      client.setQueryData<AuthStatus>(authKey, (old) => old && { ...old, user });
      void client.invalidateQueries({ queryKey: peopleKey });
      void client.invalidateQueries({ queryKey: usersKey });
    },
  });
};

export const useUpdateProfile = () =>
  useProfileMutation((body: { displayName: string }) =>
    request<{ user: User }>('/api/auth/profile', json('PUT', body)),
  );

/** アイコンを PNG で送る（画面側で正方形に縮めたもの） */
export const useUploadAvatar = () =>
  useProfileMutation((image: Blob) =>
    request<{ user: User }>('/api/auth/avatar', { method: 'PUT', body: image }),
  );

export const useDeleteAvatar = () =>
  useProfileMutation(() => request<{ user: User }>('/api/auth/avatar', { method: 'DELETE' }));

export const avatarUrl = (person: Pick<Person, 'id' | 'avatarVersion'>) =>
  `/api/kagami/avatars/${person.id}?v=${person.avatarVersion}`;

/** 全ユーザーの表示名とアイコン（ID → Person） */
export const usePeople = () =>
  useQuery({
    queryKey: peopleKey,
    queryFn: async () => {
      const people = await request<Person[]>('/api/kagami/people');
      return new Map(people.map((person) => [person.id, person]));
    },
    staleTime: 60 * 1000,
  });
