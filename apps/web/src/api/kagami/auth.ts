import { useIsMutating, useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import { queryClient } from '../../queryClient.ts';

/** Kagami の server の API（ログイン・ユーザー・予約者・チューナーの使用状況） */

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
type AuthStatus = { setupRequired: boolean; user?: User };

const authKey = ['auth'] as const;
const usersKey = ['users'] as const;
const peopleKey = ['people'] as const;
export const ownersKey = ['owners'] as const;
/** 予約・ルールを作る mutation の key。作っている間は、作成者が分からなくても「不明」と出さない */
export const createReserveKey = ['reserves', 'create'] as const;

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

/** 予約とルールを作った人（予約・ルールの ID → ユーザー ID。削除されたユーザーは空文字） */
type Owners = { reserves: Record<string, string>; rules: Record<string, string> };

export const useOwners = () =>
  useQuery({
    queryKey: ownersKey,
    queryFn: () => request<Owners>('/api/kagami/owners'),
  });

/**
 * 作成者の一覧を取り直している間か、予約・ルールを作っている間は true。
 * 予約の一覧は EPGStation の通知で先に新しくなるので、その間に作成者が見つからなくても「不明」とせずに待つ
 */
export const useOwnersPending = () => {
  const owners = useOwners();
  const creating = useIsMutating({ mutationKey: createReserveKey });
  return owners.isFetching || creating > 0;
};

/** 自分が作った予約・ルールを、作成者の一覧の取り直しを待たずに自分のものとして出す */
export const rememberOwner = (kind: keyof Owners, id: number) => {
  const user = queryClient.getQueryData<AuthStatus>(authKey)?.user;
  if (user) {
    queryClient.setQueryData<Owners>(
      ownersKey,
      (owners) => owners && { ...owners, [kind]: { ...owners[kind], [id]: user.id } },
    );
  }
  void queryClient.invalidateQueries({ queryKey: ownersKey });
};

/**
 * 予約した人のユーザー ID。ルールの予約はルールを作った人。
 * 削除されたユーザーは空文字、Kagami を通さずに作られたものは undefined
 */
export const reserveOwner = (
  owners: Owners | undefined,
  reserve: { id: number; ruleId?: number },
): string | undefined =>
  owners?.reserves[reserve.id] ??
  (reserve.ruleId !== undefined ? owners?.rules[reserve.ruleId] : undefined);

/** トップページで流すチャンネル。全員に同じものを返す（1 本のチューナーを取り合わないように） */
type HomeChannel = {
  channelId: number;
  reason: 'viewing' | 'recording' | 'last' | 'default' | 'none';
};

export const useHomeChannel = () =>
  useQuery({
    queryKey: ['home'],
    queryFn: () => request<HomeChannel>('/api/kagami/home'),
    refetchInterval: 15 * 1000,
  });

/** チューナーを今使っている視聴と録画 */
type TunerStatus = {
  viewers: { userId: string; channelId: number }[];
  recordings: { name: string; channelId: number; endAt: number }[];
};

export const useTunerStatus = () =>
  useQuery({
    queryKey: ['tuner'],
    queryFn: () => request<TunerStatus>('/api/kagami/tuner'),
    refetchInterval: 10 * 1000,
  });

export type StorageAction = 'block' | 'remove' | 'warn';
export type StorageLimit = { bytes: number; action: StorageAction };
type StorageEvent = { at: number; kind: 'skipped' | 'canceled' | 'removed'; name: string };
type StorageStatus = { used: number; limit: StorageLimit; over: boolean; events: StorageEvent[] };

const storageKey = ['storage'] as const;

/** 録画の合計と上限 */
export const useStorageStatus = () =>
  useQuery({
    queryKey: storageKey,
    queryFn: () => request<StorageStatus>('/api/kagami/storage'),
    refetchInterval: 60 * 1000,
  });

export const useUpdateStorageLimit = () => {
  const client = useQueryClient();
  return useMutation({
    mutationFn: (limit: StorageLimit) =>
      request<StorageStatus>('/api/kagami/storage', json('PUT', limit)),
    onSuccess: (data) => client.setQueryData(storageKey, data),
  });
};

/** 上限を超えていて新しい予約を受け付けないとき、その理由 */
export const reserveBlockedReason = (status: StorageStatus | undefined) =>
  status?.over && status.limit.action === 'block'
    ? '録画の容量が上限を超えているので、新しく予約できません。'
    : undefined;
