import { describe, expect, it } from 'vitest';
import { cnLevel } from './cnLevel.ts';

describe('cnLevel', () => {
  it('C/N が高いほど本数が多い', () => {
    expect(cnLevel(25).bars).toBe(4);
    expect(cnLevel(19.4)).toMatchObject({ bars: 3, tone: 'good' });
    expect(cnLevel(17.5)).toMatchObject({ bars: 2, tone: 'warn' });
    expect(cnLevel(16.3)).toMatchObject({ bars: 1, tone: 'bad' });
    expect(cnLevel(10)).toMatchObject({ bars: 0, tone: 'bad' });
  });

  it('ラベルに dB を出す', () => {
    expect(cnLevel(19.44).label).toContain('19.4 dB');
  });
});
