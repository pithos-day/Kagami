import { describe, expect, it } from 'vitest';
import {
  channelControl,
  dropPending,
  nextDatacastKey,
  pendingSettings,
  playOnTvUnavailableReason,
  powerUnavailableReason,
  qualityControl,
  reachedRecordedEnd,
  recordedControl,
  remoteUnavailableReason,
  retryDelay,
  settlePending,
  tvDatacastReport,
  tvQuality,
  tvRemoteState,
  tvStartPosition,
  tvStreamChoices,
  tvSubAudioUrl,
  tvsOn,
} from './tvRemote.ts';

describe('tvsOn', () => {
  it('つながっていて電源がオンの TV だけを、並びを変えずに返す', () => {
    const on1 = { id: 'a', connected: true, power: true };
    const off = { id: 'b', connected: true, power: false };
    const offline = { id: 'c', connected: false, power: true };
    const on2 = { id: 'd', connected: true, power: true };
    expect(tvsOn([on1, off, offline, on2])).toEqual([on1, on2]);
    expect(tvsOn([off, offline])).toEqual([]);
  });
});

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

describe('recordedControl', () => {
  const recorded = { id: 3, videoFileId: 31, position: 120 };

  it('オフなら電源も入れる', () => {
    expect(recordedControl({ connected: true, power: false }, recorded)).toEqual({
      power: true,
      recorded,
    });
  });

  it('オンなら録画だけを送る', () => {
    expect(recordedControl({ connected: true, power: true }, recorded)).toEqual({ recorded });
  });
});

describe('playOnTvUnavailableReason', () => {
  it('つながっている TV なら、オフでも流せる', () => {
    expect(playOnTvUnavailableReason({ connected: true, power: false }, 31)).toBeUndefined();
  });

  it('つながっていない TV では流せない', () => {
    expect(playOnTvUnavailableReason({ connected: false, power: true }, 31)).toBeDefined();
  });

  it('録画のファイルがなければ流せない', () => {
    expect(playOnTvUnavailableReason({ connected: true, power: true }, undefined)).toBeDefined();
  });
});

describe('tvStartPosition', () => {
  it('いま見ている位置から流す', () => {
    expect(tvStartPosition(300, 100, 3600)).toBe(300);
  });

  it('見ていなければ前回の続きから流す', () => {
    expect(tvStartPosition(undefined, 100, 3600)).toBe(100);
  });

  it('始めのほうと終わりのほうなら最初から流す', () => {
    expect(tvStartPosition(5, 100, 3600)).toBe(0);
    expect(tvStartPosition(3590, undefined, 3600)).toBe(0);
    expect(tvStartPosition(undefined, undefined, 3600)).toBe(0);
  });
});

describe('tvQuality / qualityControl', () => {
  const names = ['1080p', '720p'];

  it('TV の設定の画質で流し、なければ既定の画質にする', () => {
    expect(tvQuality('720p', names, '1080p')).toBe('720p');
    expect(tvQuality(undefined, names, '1080p')).toBe('1080p');
  });

  it('選べなくなった画質なら既定の画質にする', () => {
    expect(tvQuality('480p', names, '1080p')).toBe('1080p');
    expect(tvQuality('720p', [], undefined)).toBeUndefined();
  });

  it('既定の画質を選んだら、設定を消す', () => {
    expect(qualityControl('720p', '1080p')).toEqual({ quality: '720p' });
    expect(qualityControl('1080p', '1080p')).toEqual({ quality: '' });
  });
});

describe('tvSubAudioUrl / tvStreamChoices', () => {
  const archive = {
    state: 'done' as const,
    tsVideoFileId: 30,
    encodedVideoFileId: 31,
    subAudio: true,
  };
  const recorded = { id: 3, videoFileId: 31, name: '映画', requestedAt: 0, position: 0, archive };
  const on = { connected: true, power: true };

  it('副音声は、それを保存した mp4 を流しているときだけ', () => {
    expect(tvSubAudioUrl(recorded)).toBe('/api/kagami/recorded/3/sub-audio');
    expect(tvSubAudioUrl({ ...recorded, videoFileId: 32 })).toBeUndefined();
    expect(
      tvSubAudioUrl({ ...recorded, archive: { ...archive, subAudio: false } }),
    ).toBeUndefined();
    expect(tvSubAudioUrl({ ...recorded, archive: undefined })).toBeUndefined();
  });

  it('ライブと TS の録画では、音声も画質も選べる', () => {
    expect(tvStreamChoices(on, undefined)).toEqual({ audio: true, quality: true });
    expect(tvStreamChoices({ ...on, recorded }, 'ts')).toEqual({ audio: true, quality: true });
  });

  it('mp4 の録画では、副音声があるときに音声だけを選べる', () => {
    expect(tvStreamChoices({ ...on, recorded }, 'encoded')).toEqual({
      audio: true,
      quality: false,
    });
    expect(
      tvStreamChoices({ ...on, recorded: { ...recorded, archive: undefined } }, 'encoded'),
    ).toEqual({ audio: false, quality: false });
  });

  it('オフ・つながっていない・ファイルの種類がまだ分からないときは選べない', () => {
    const none = { audio: false, quality: false };
    expect(tvStreamChoices({ connected: true, power: false }, undefined)).toEqual(none);
    expect(tvStreamChoices({ connected: false, power: true }, undefined)).toEqual(none);
    expect(tvStreamChoices({ ...on, recorded }, undefined)).toEqual(none);
  });
});

describe('reachedRecordedEnd', () => {
  it('終わりの近くで止まったら終わったとみなす', () => {
    expect(reachedRecordedEnd(3597, 3600)).toBe(true);
    expect(reachedRecordedEnd(3600, 3600)).toBe(true);
  });

  it('途中で止まったときは終わっていない', () => {
    expect(reachedRecordedEnd(1800, 3600)).toBe(false);
  });

  it('長さが分からなければ終わっていない', () => {
    expect(reachedRecordedEnd(1800, undefined)).toBe(false);
    expect(reachedRecordedEnd(1800, Number.NaN)).toBe(false);
  });
});

describe('pendingSettings / settlePending / dropPending', () => {
  it('音量・消音・字幕・実況コメントだけを、押した時点で効かせる', () => {
    expect(pendingSettings({ captions: true, channelId: 5 })).toEqual({ captions: true });
    expect(pendingSettings({ volume: 30, muted: false })).toEqual({ volume: 30, muted: false });
  });

  it('TV の状態が同じ値になった項目を外し、外すものがなければ同じものを返す', () => {
    const pending = { captions: true, volume: 30 };
    expect(settlePending(pending, { volume: 30, captions: false })).toEqual({ captions: true });
    expect(settlePending(pending, { volume: 50 })).toBe(pending);
    // 届いていない（undefined の）on / off はオフとみなす
    expect(settlePending({ comments: false }, { volume: 50 })).toEqual({});
  });

  it('失敗した操作の値だけを外す', () => {
    expect(dropPending({ captions: true, volume: 30 }, { captions: true })).toEqual({ volume: 30 });
    expect(dropPending({ captions: false }, { captions: true })).toEqual({ captions: false });
  });
});
