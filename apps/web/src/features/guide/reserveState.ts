import type { ReserveLists } from '../../api/epgstation/client.ts';

type ReserveState = 'normal' | 'conflict' | 'skip' | 'overlap';

export type ReserveMark = { reserveId: number; state: ReserveState; ruleId?: number };

const ORDER: [keyof ReserveLists, ReserveState][] = [
  ['normal', 'normal'],
  ['conflicts', 'conflict'],
  ['skips', 'skip'],
  ['overlaps', 'overlap'],
];

/** 予約リストを programId から引ける Map にする（時刻指定予約は programId を持たないので除く） */
export const reserveMarksByProgram = (
  lists: ReserveLists | undefined,
): Map<number, ReserveMark> => {
  const marks = new Map<number, ReserveMark>();
  if (!lists) return marks;
  for (const [key, state] of ORDER) {
    for (const item of lists[key]) {
      if (item.programId !== undefined) {
        marks.set(item.programId, { reserveId: item.reserveId, state, ruleId: item.ruleId });
      }
    }
  }
  return marks;
};
