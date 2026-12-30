import { describe, expect, it } from 'vitest';
import { archiveGaveUp, awaitsArchive, pendingArchive } from './archive.ts';

describe('archiveGaveUp', () => {
  const failed = { state: 'failed', tsVideoFileId: 1, attempts: 1 } as const;

  it('3 回失敗したら、もうやり直さない', () => {
    expect(archiveGaveUp({ ...failed, attempts: 2 })).toBe(false);
    expect(archiveGaveUp({ ...failed, attempts: 3 })).toBe(true);
  });

  it('やり直しても直らない失敗は、1 回目でもうやり直さない', () => {
    expect(archiveGaveUp({ ...failed, permanent: true })).toBe(true);
  });

  it('失敗していなければ false', () => {
    expect(archiveGaveUp({ ...failed, state: 'done', attempts: 3 })).toBe(false);
  });
});

describe('awaitsArchive', () => {
  const failed = { state: 'failed', tsVideoFileId: 1, attempts: 1 } as const;

  it('記録がなければ、対象の時刻より後に終わった録画だけ待つ', () => {
    expect(awaitsArchive(undefined, { endAt: 1000 }, 1000)).toBe(true);
    expect(awaitsArchive(undefined, { endAt: 999 }, 1000)).toBe(false);
    expect(awaitsArchive(undefined, { endAt: 999 }, 0)).toBe(true);
  });

  it('エンコードを切っていれば（時刻が届かなければ）待たない', () => {
    expect(awaitsArchive(undefined, { endAt: 1000 }, undefined)).toBe(false);
  });

  it('記録があれば、時刻に関係なく、あきらめるまで待つ', () => {
    expect(awaitsArchive(failed, { endAt: 1 }, 1000)).toBe(true);
    expect(awaitsArchive({ ...failed, attempts: 3 }, { endAt: 2000 }, 1000)).toBe(false);
  });
});

describe('pendingArchive', () => {
  const ts = { isRecording: false, videoFiles: [{ type: 'ts' }] };
  const gaveUp = {
    state: 'failed',
    tsVideoFileId: 1,
    attempts: 3,
    error: 'EPGStation に登録できません',
  } as const;

  it('エンコードが終わっているか、記録がなければ出さない', () => {
    expect(pendingArchive(undefined, ts)).toBeUndefined();
    expect(pendingArchive({ ...gaveUp, state: 'done' }, ts)).toBeUndefined();
  });

  it('エンコード中と、自動でやり直すのを待っている失敗', () => {
    expect(pendingArchive({ ...gaveUp, state: 'encoding' }, ts)).toEqual({ state: 'encoding' });
    expect(pendingArchive({ ...gaveUp, attempts: 0, error: undefined }, ts)).toEqual({
      state: 'waiting',
    });
  });

  it('あきらめた失敗は、理由と一緒に返し、やり直せる', () => {
    expect(pendingArchive(gaveUp, ts)).toEqual({
      state: 'failed',
      error: 'EPGStation に登録できません',
      blocked: undefined,
    });
  });

  it('録画中と、元の TS が残っていない録画はやり直せない', () => {
    expect(pendingArchive(gaveUp, { ...ts, isRecording: true })).toMatchObject({
      blocked: 'recording',
    });
    expect(
      pendingArchive(gaveUp, { isRecording: false, videoFiles: [{ type: 'encoded' }] }),
    ).toMatchObject({ blocked: 'noTs' });
    expect(pendingArchive(gaveUp, { isRecording: false })).toMatchObject({ blocked: 'noTs' });
  });
});
