/**
 * 予約に対してできる操作。
 * - unskip / unoverlap: ルールの予約の除外・重複を解除して、録画する
 * - skip: ルールの予約を除外する
 * - cancel: 手動の予約を取り消す
 */
export type ReserveAction = 'unskip' | 'unoverlap' | 'skip' | 'cancel';

type Reserve = { ruleId?: number; isSkip: boolean; isOverlap: boolean };

/**
 * user が予約にできる操作。できなければ undefined（server でも同じことを確かめる）。
 * ルールの予約は管理者だけ。手動の予約は、管理者と入れた本人（owner）が取り消せる。
 * 重複の予約はもともと録画されないので、除外ではなく解除を出す（EPGStation は重複の予約を除外できない）
 */
export const reserveAction = (
  reserve: Reserve,
  user: { id: string; role: 'admin' | 'user' },
  owner: string | undefined,
): ReserveAction | undefined => {
  const isAdmin = user.role === 'admin';
  if (reserve.ruleId === undefined) return isAdmin || owner === user.id ? 'cancel' : undefined;
  if (!isAdmin) return undefined;
  if (reserve.isSkip) return 'unskip';
  return reserve.isOverlap ? 'unoverlap' : 'skip';
};
