import { describe, expect, it } from 'vitest';
import { programCoverage, rawSaveState } from './rawCoverage.ts';

const S = 1000;
const KEEP = 3 * 3600 * S;

describe('programCoverage', () => {
  it('番組の全部が残っていれば途切れなし', () => {
    const c = programCoverage([{ startAt: -10 * S, endAt: 700 * S }], 0, 600 * S, KEEP);
    expect(c).toMatchObject({ gaps: false, saveable: true, ratio: 1, coveredMs: 600 * S });
    expect(c.segments).toEqual([{ from: 0, to: 1 }]);
    // 消え始めるのは、番組の中で一番古く残っている時刻から KEEP 後
    expect(c.expiresAt).toBe(KEEP);
  });

  it('始まりが少し遅れただけなら途切れとみなさない', () => {
    expect(programCoverage([{ startAt: 2 * S, endAt: 600 * S }], 0, 600 * S, KEEP).gaps).toBe(
      false,
    );
  });

  it('途中の途切れと、番組の外の区間', () => {
    const c = programCoverage(
      [
        { startAt: -100 * S, endAt: -50 * S },
        { startAt: 0, endAt: 150 * S },
        { startAt: 300 * S, endAt: 600 * S },
      ],
      0,
      600 * S,
      KEEP,
    );
    expect(c).toMatchObject({ gaps: true, saveable: true, ratio: 0.75 });
    expect(c.segments).toEqual([
      { from: 0, to: 0.25 },
      { from: 0.5, to: 1 },
    ]);
  });

  it('途中から見始めた・途中でやめただけなら途切れなし（前後は保存しない）', () => {
    expect(programCoverage([{ startAt: 300 * S, endAt: 600 * S }], 0, 600 * S, KEEP).gaps).toBe(
      false,
    );
    expect(programCoverage([{ startAt: 0, endAt: 500 * S }], 0, 600 * S, KEEP).gaps).toBe(false);
  });

  it('残っていない・短すぎる番組は保存できない', () => {
    expect(programCoverage(undefined, 0, 600 * S, KEEP)).toMatchObject({
      saveable: false,
      coveredMs: 0,
      expiresAt: undefined,
      segments: [],
    });
    expect(programCoverage([{ startAt: 0, endAt: 4 * S }], 0, 600 * S, KEEP).saveable).toBe(false);
  });
});

describe('rawSaveState', () => {
  const full = programCoverage([{ startAt: 0, endAt: 600 * S }], 0, 600 * S, KEEP);
  const gapped = programCoverage(
    [
      { startAt: 0, endAt: 100 * S },
      { startAt: 200 * S, endAt: 600 * S },
    ],
    0,
    600 * S,
    KEEP,
  );
  const none = programCoverage([], 0, 600 * S, KEEP);
  const base = { enabled: true, ended: true, coverage: full, saving: false, storageBlocked: false };

  it('保存できない設定・終わっていない番組・まだ分からないときは出さない', () => {
    expect(rawSaveState({ ...base, enabled: false }).kind).toBe('hidden');
    expect(rawSaveState({ ...base, enabled: undefined }).kind).toBe('hidden');
    expect(rawSaveState({ ...base, ended: false }).kind).toBe('hidden');
    expect(rawSaveState({ ...base, coverage: undefined }).kind).toBe('hidden');
  });

  it('押せない理由', () => {
    expect(rawSaveState({ ...base, saving: true })).toEqual({ kind: 'blocked', reason: 'saving' });
    expect(rawSaveState({ ...base, coverage: none })).toEqual({ kind: 'blocked', reason: 'none' });
    expect(rawSaveState({ ...base, storageBlocked: true })).toEqual({
      kind: 'blocked',
      reason: 'storage',
    });
  });

  it('途切れていれば確かめてから保存する', () => {
    expect(rawSaveState(base)).toEqual({ kind: 'ready', confirmGaps: false });
    expect(rawSaveState({ ...base, coverage: gapped })).toEqual({
      kind: 'ready',
      confirmGaps: true,
    });
  });
});
