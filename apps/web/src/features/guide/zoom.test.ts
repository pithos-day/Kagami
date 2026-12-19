import { describe, expect, it } from 'vitest';
import { settingDefaults } from '../../lib/settingDefaults.ts';
import {
  clampPxPerMinute,
  MAX_PX_PER_MINUTE,
  MIN_PX_PER_MINUTE,
  parsePxPerMinute,
  wheelZoomFactor,
  zoomedScrollTop,
} from './zoom.ts';

describe('clampPxPerMinute', () => {
  it('下限と上限に収める', () => {
    expect(clampPxPerMinute(0.1)).toBe(MIN_PX_PER_MINUTE);
    expect(clampPxPerMinute(100)).toBe(MAX_PX_PER_MINUTE);
    expect(clampPxPerMinute(4.5)).toBe(4.5);
  });
});

describe('wheelZoomFactor', () => {
  it('上に回す（deltaY が負）と広がり、下に回すと狭まる', () => {
    expect(wheelZoomFactor(-10, 0)).toBeGreaterThan(1);
    expect(wheelZoomFactor(10, 0)).toBeLessThan(1);
  });

  it('トラックパッドのピンチの小さな動きは、Chrome の倍率どおりにする', () => {
    expect(wheelZoomFactor(-100 * Math.log(1.1), 0)).toBeCloseTo(1.1);
  });

  it('マウスのホイール 1 段でも変わりすぎない', () => {
    expect(wheelZoomFactor(-100, 0)).toBeCloseTo(Math.exp(0.25));
    expect(wheelZoomFactor(100, 0)).toBeCloseTo(Math.exp(-0.25));
  });

  it('行単位（Firefox のマウス）は px に直す', () => {
    expect(wheelZoomFactor(-1, 1)).toBeCloseTo(Math.exp(0.16));
  });
});

describe('zoomedScrollTop', () => {
  it('指の位置にある時刻が同じ高さに残る', () => {
    // 局名の行 40px、スクロール 1000px、指は上端から 240px（表の中では 1200px の位置）
    const top = zoomedScrollTop({ scrollTop: 1000, anchorY: 240, header: 40, from: 3, to: 6 });
    expect(top + 200).toBe(2400);
  });

  it('上端より上には行かない', () => {
    expect(zoomedScrollTop({ scrollTop: 0, anchorY: 300, header: 40, from: 6, to: 3 })).toBe(0);
  });

  it('局名の行の上で操作したときは、表の上端の時刻を残す', () => {
    expect(zoomedScrollTop({ scrollTop: 900, anchorY: 10, header: 40, from: 3, to: 6 })).toBe(1800);
  });
});

describe('parsePxPerMinute', () => {
  it('保存がない・壊れているときは既定', () => {
    const fallback = settingDefaults['kagami.guide.pxPerMinute'];
    expect(parsePxPerMinute(null)).toBe(fallback);
    expect(parsePxPerMinute('abc')).toBe(fallback);
  });

  it('範囲の外の値は収める', () => {
    expect(parsePxPerMinute('4.5')).toBe(4.5);
    expect(parsePxPerMinute('999')).toBe(MAX_PX_PER_MINUTE);
  });
});
