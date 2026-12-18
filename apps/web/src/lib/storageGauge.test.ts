import { describe, expect, it } from 'vitest';
import { storageGauge } from './storageGauge.ts';

const GB = 1024 ** 3;

describe('storageGauge', () => {
  it('上限がなければゲージを出さない', () => {
    expect(storageGauge({ used: 300 * GB, limit: 0, available: 120 * GB })).toBeUndefined();
  });

  it('上限までの残りよりディスクの空きが少ないと、足りない分を右から出す', () => {
    const gauge = storageGauge({ used: 300 * GB, limit: 500 * GB, available: 120 * GB });
    expect(gauge?.used).toBeCloseTo(0.6);
    expect(gauge?.unreachable).toBeCloseTo(0.16);
  });

  it('ディスクの空きが足りていれば、足りない分はない', () => {
    expect(
      storageGauge({ used: 300 * GB, limit: 500 * GB, available: 200 * GB })?.unreachable,
    ).toBe(0);
    expect(
      storageGauge({ used: 300 * GB, limit: 500 * GB, available: 900 * GB })?.unreachable,
    ).toBe(0);
  });

  it('ディスクの空きがなければ、使った分の右がすべて足りない分になる', () => {
    const gauge = storageGauge({ used: 300 * GB, limit: 500 * GB, available: 0 });
    expect(gauge?.used).toBeCloseTo(0.6);
    expect(gauge?.unreachable).toBeCloseTo(0.4);
  });

  it('ディスクの空きがまだ分からなければ、足りない分を出さない', () => {
    expect(
      storageGauge({ used: 300 * GB, limit: 500 * GB, available: undefined })?.unreachable,
    ).toBe(0);
  });

  it('上限を超えていれば、ゲージは埋まり、足りない分はない', () => {
    expect(storageGauge({ used: 600 * GB, limit: 500 * GB, available: 0 })).toEqual({
      used: 1,
      unreachable: 0,
    });
  });
});
