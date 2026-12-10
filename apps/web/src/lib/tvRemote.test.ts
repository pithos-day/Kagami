import { describe, expect, it } from 'vitest';
import {
  channelControl,
  nextDatacastKey,
  powerUnavailableReason,
  remoteUnavailableReason,
  retryDelay,
  tvDatacastReport,
  tvRemoteState,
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

describe('tvDatacastReport / tvRemoteState', () => {
  it('出しているデータ放送の状態を、リモコンで同じ形に戻せる', () => {
    const report = tvDatacastReport(undefined, {
      loaded: true,
      visible: false,
      usedKeys: new Set(['basic', 'data-button']),
    });
    expect(JSON.parse(JSON.stringify(report))).toEqual({
      open: true,
      loaded: true,
      visible: false,
      usedKeys: ['basic', 'data-button'],
    });
    expect(tvRemoteState(report)).toEqual({
      loaded: true,
      visible: false,
      usedKeys: new Set(['basic', 'data-button']),
    });
  });

  it('出していなければ、出せない理由だけを知らせ、リモコンでは閉じている', () => {
    const report = tvDatacastReport('データ放送のない番組です', undefined);
    expect(report).toEqual({ disabledReason: 'データ放送のない番組です' });
    expect(tvRemoteState(report)).toBeUndefined();
    expect(tvRemoteState(undefined)).toBeUndefined();
  });
});

describe('nextDatacastKey', () => {
  it('開いたあとに押されたキーだけを押す', () => {
    expect(nextDatacastKey(3, { seq: 3, key: 21 })).toBeUndefined();
    expect(nextDatacastKey(3, { seq: 4, key: 21 })).toBe(21);
    expect(nextDatacastKey(0, undefined)).toBeUndefined();
  });
});
