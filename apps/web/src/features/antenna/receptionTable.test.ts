import { describe, expect, it } from 'vitest';
import { receptionTable } from './receptionTable.ts';

const sample = (channelId: number, tuner: string) => ({
  channelId,
  tuner,
  at: 0,
  ok: true,
  packets: 100,
  errors: 0,
});

describe('receptionTable', () => {
  const channels = [
    { id: 1, name: 'HBC' },
    { id: 2, name: 'STV' },
    { id: 3, name: 'TVh' },
  ];

  it('チャンネルの順に並べ、チューナーは名前の順にする', () => {
    const a = sample(2, 'T2');
    const b = sample(1, 'T1');
    const c = sample(1, 'T2');
    const { tuners, rows } = receptionTable([a, b, c], channels);
    expect(tuners).toEqual(['T1', 'T2']);
    expect(rows).toEqual([
      { channelId: 1, name: 'HBC', cells: [b, c] },
      { channelId: 2, name: 'STV', cells: [undefined, a] },
    ]);
  });

  it('1 回も測っていないチャンネルと、一覧にないチャンネルは出さない', () => {
    const { rows } = receptionTable([sample(3, 'T1'), sample(9, 'T1')], channels);
    expect(rows.map((r) => r.channelId)).toEqual([3]);
  });
});
