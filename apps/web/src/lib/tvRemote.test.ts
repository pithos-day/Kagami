import { describe, expect, it } from 'vitest';
import {
  channelControl,
  powerUnavailableReason,
  remoteUnavailableReason,
  retryDelay,
} from './tvRemote.ts';

describe('remoteUnavailableReason', () => {
  it('つながっていない TV は操作できない', () => {
    expect(remoteUnavailableReason({ connected: false, power: false })).toBeDefined();
    expect(remoteUnavailableReason({ connected: false, power: true })).toBeDefined();
  });

  it('つながっていればオフでも操作できる', () => {
    expect(remoteUnavailableReason({ connected: true, power: false })).toBeUndefined();
  });
});

describe('powerUnavailableReason', () => {
  it('つながっていなくても、オンなら消せる', () => {
    expect(powerUnavailableReason({ connected: false, power: true })).toBeUndefined();
  });

  it('つながっていなければ、つけられない', () => {
    expect(powerUnavailableReason({ connected: false, power: false })).toBeDefined();
  });
});

describe('channelControl', () => {
  it('オフならチャンネルと一緒に電源を入れる', () => {
    expect(channelControl({ connected: true, power: false }, 5)).toEqual({
      power: true,
      channelId: 5,
    });
  });

  it('オンならチャンネルだけを変える', () => {
    expect(channelControl({ connected: true, power: true }, 5)).toEqual({ channelId: 5 });
  });
});

describe('retryDelay', () => {
  it('続けて失敗するほど長く待ち、1 分で止める', () => {
    expect(retryDelay(1)).toBe(5000);
    expect(retryDelay(2)).toBe(10000);
    expect(retryDelay(3)).toBe(20000);
    expect(retryDelay(10)).toBe(60000);
  });
});
