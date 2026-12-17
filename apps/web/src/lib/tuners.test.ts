import { describe, expect, it } from 'vitest';
import { competingTypes, tunersFit, tunersFor } from './tuners.ts';

// 地上波 1 本、BS だけ 1 本、BS・CS を両方受信できる 1 本
const tuners = {
  total: 3,
  free: 2,
  groups: [
    { types: ['GR'], total: 1, free: 1 },
    { types: ['BS'], total: 1, free: 0 },
    { types: ['BS', 'CS'], total: 1, free: 1 },
  ],
};

describe('tunersFor', () => {
  it('その放送波を受信できるチューナーだけを数える', () => {
    expect(tunersFor(tuners, 'GR')).toEqual({ total: 1, free: 1 });
    expect(tunersFor(tuners, 'BS')).toEqual({ total: 2, free: 1 });
    expect(tunersFor(tuners, 'SKY')).toEqual({ total: 0, free: 0 });
  });

  it('放送波か groups が分からなければ、全部のチューナーを数える', () => {
    expect(tunersFor(tuners, undefined)).toEqual({ total: 3, free: 2 });
    expect(tunersFor({ total: 3, free: 2 }, 'BS')).toEqual({ total: 3, free: 2 });
  });
});

describe('competingTypes', () => {
  it('同じチューナーを使う放送波をまとめる', () => {
    expect([...(competingTypes(tuners, 'CS') ?? [])].sort()).toEqual(['BS', 'CS']);
    expect([...(competingTypes(tuners, 'GR') ?? [])]).toEqual(['GR']);
    expect(competingTypes(tuners, undefined)).toBeUndefined();
  });
});

describe('tunersFit', () => {
  it('放送波ごとに、受信できるチューナーへ割り当てる', () => {
    expect(tunersFit(tuners, ['GR', 'BS', 'CS'])).toBe(true);
    expect(tunersFit(tuners, ['GR', 'GR'])).toBe(false);
    expect(tunersFit(tuners, ['CS', 'CS'])).toBe(false);
  });

  it('先に BS が両用のチューナーを取っても、CS に譲って BS だけのチューナーへ移す', () => {
    const order = { total: 2, free: 2, groups: [tuners.groups[2], tuners.groups[1]] as const };
    expect(tunersFit(order, ['BS', 'CS'])).toBe(true);
  });

  it('groups がなければ総数で比べ、放送波の分からないチャンネルはどのチューナーでもよい', () => {
    expect(tunersFit({ total: 2, free: 2 }, ['GR', 'BS'])).toBe(true);
    expect(tunersFit({ total: 1, free: 1 }, ['GR', 'BS'])).toBe(false);
    expect(tunersFit(tuners, [undefined, undefined, undefined])).toBe(true);
    expect(tunersFit(tuners, [undefined, undefined, undefined, undefined])).toBe(false);
  });

  it('放送波の分からないチューナー（types が空）は、どの放送波にも使える', () => {
    const untyped = { total: 2, free: 2, groups: [{ types: [], total: 2, free: 2 }] };
    expect(tunersFit(untyped, ['GR', 'BS'])).toBe(true);
    expect(tunersFit(untyped, ['GR', 'BS', 'CS'])).toBe(false);
    expect(tunersFor(untyped, 'BS')).toEqual({ total: 2, free: 2 });
    expect(competingTypes(untyped, 'BS')).toBeUndefined();
  });
});
