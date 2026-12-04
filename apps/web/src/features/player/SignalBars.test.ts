import { describe, expect, it } from 'vitest';
import { signalLevel } from './SignalBars.tsx';

describe('signalLevel', () => {
  it('欠けがなければ 4 本', () => {
    expect(signalLevel({ packets: 10000, errors: 0, idleSeconds: 0.1 })).toMatchObject({
      bars: 4,
      tone: 'good',
    });
  });

  it('欠けが増えると減って色が変わる', () => {
    expect(signalLevel({ packets: 10000, errors: 10, idleSeconds: 0 }).tone).toBe('warn');
    expect(signalLevel({ packets: 10000, errors: 100, idleSeconds: 0 }).tone).toBe('bad');
    expect(signalLevel({ packets: 10000, errors: 1000, idleSeconds: 0 }).bars).toBe(0);
  });

  it('まだデータが届いていなければ読み込み中（受信が悪いとは区別する）', () => {
    expect(signalLevel(undefined).tone).toBe('loading');
    expect(signalLevel({ packets: 0, errors: 0, idleSeconds: 0 }).tone).toBe('loading');
  });

  it('データが届かなくなったら 0 本', () => {
    expect(signalLevel({ packets: 10000, errors: 0, idleSeconds: 8 }).bars).toBe(0);
  });
});
