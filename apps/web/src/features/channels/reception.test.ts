import { describe, expect, it } from 'vitest';
import { receptionLabel } from './reception.ts';

describe('receptionLabel', () => {
  it('C/N が低いときは、チューナーと C/N を添える', () => {
    expect(
      receptionLabel({
        channelId: 1,
        level: 'bad',
        reason: 'cn',
        tuner: 'PX-Q3PE5-T1',
        cn: 15.18,
        at: 0,
      }),
    ).toBe('受信が弱い（PX-Q3PE5-T1、C/N 15.2 dB）');
    expect(
      receptionLabel({ channelId: 1, level: 'weak', reason: 'cn', tuner: 'T2', cn: 18, at: 0 }),
    ).toBe('受信がやや弱い（T2、C/N 18.0 dB）');
  });

  it('受信できなかったとき', () => {
    expect(
      receptionLabel({ channelId: 1, level: 'bad', reason: 'failed', tuner: 'T1', at: 0 }),
    ).toBe('受信できませんでした（T1）');
  });

  it('チューナーも C/N も分からなければ、理由だけにする', () => {
    expect(receptionLabel({ channelId: 1, level: 'bad', reason: 'failed', at: 0 })).toBe(
      '受信できませんでした',
    );
  });
});
