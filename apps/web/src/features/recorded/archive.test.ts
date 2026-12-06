import { describe, expect, it } from 'vitest';
import { archiveGaveUp } from './archive.ts';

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
