import { describe, expect, it } from 'vitest';
import { reserveAction } from './reserveAction.ts';

const admin = { id: 'a', role: 'admin' } as const;
const user = { id: 'u', role: 'user' } as const;
const manual = { isSkip: false, isOverlap: false };
const rule = { ...manual, ruleId: 1 };

describe('reserveAction', () => {
  it('手動の予約は、管理者と入れた本人だけが取り消せる', () => {
    expect(reserveAction(manual, admin, 'u')).toBe('cancel');
    expect(reserveAction(manual, user, 'u')).toBe('cancel');
    expect(reserveAction(manual, user, 'other')).toBeUndefined();
    // Kagami の外で入れた予約と、入れた人が削除された予約
    expect(reserveAction(manual, user, undefined)).toBeUndefined();
    expect(reserveAction(manual, user, '')).toBeUndefined();
  });

  it('ルールの予約は管理者だけ。状態に合わせて除外か解除を出す', () => {
    expect(reserveAction(rule, admin, 'a')).toBe('skip');
    expect(reserveAction({ ...rule, isSkip: true }, admin, 'a')).toBe('unskip');
    expect(reserveAction({ ...rule, isOverlap: true }, admin, 'a')).toBe('unoverlap');
    expect(reserveAction(rule, user, 'u')).toBeUndefined();
  });
});
