import { useIsMutating, useQuery } from '@tanstack/react-query';
import { queryClient } from '../../queryClient.ts';
import type { AuthStatus } from './auth.ts';
import { authKey, request } from './request.ts';

export const ownersKey = ['owners'] as const;
/** 予約・ルールを作る mutation の key。作っている間は、作成者が分からなくても「不明」と出さない */
export const createReserveKey = ['reserves', 'create'] as const;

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
