import { describe, expect, it } from 'vitest';
import { hasNoCm } from './cmChannel.ts';

describe('hasNoCm', () => {
  it('NHK のチャンネルは CM が流れない', () => {
    expect(hasNoCm({ halfWidthName: 'NHK総合1・札幌' })).toBe(true);
    expect(hasNoCm({ halfWidthName: 'NHKEテレ1札幌' })).toBe(true);
  });

  it('民放と、まだ分からないチャンネルは CM の処理をする', () => {
    expect(hasNoCm({ halfWidthName: 'HBC' })).toBe(false);
    expect(hasNoCm(undefined)).toBe(false);
  });
});
