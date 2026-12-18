import { describe, expect, it } from 'vitest';
import { receptionLabel } from './reception.ts';

describe('receptionLabel', () => {
  it('理由だけを出し、チューナーの名前や C/N は出さない', () => {
    expect(
      receptionLabel({
        channelId: 1,
        level: 'bad',
        reason: 'cn',
        tuner: 'PX-Q3PE5-T1',
        cn: 15.18,
        at: 0,
      }),
    ).toBe('受信が弱い');
    expect(
      receptionLabel({ channelId: 1, level: 'weak', reason: 'cn', tuner: 'T2', cn: 18, at: 0 }),
    ).toBe('受信がやや弱い');
    expect(
      receptionLabel({ channelId: 1, level: 'bad', reason: 'failed', tuner: 'T1', at: 0 }),
    ).toBe('受信できませんでした');
  });
});
