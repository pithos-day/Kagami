import { describe, expect, it } from 'vitest';
import { cmTargetFile, recordedCmState } from './recordedCm.ts';

describe('cmTargetFile', () => {
  const files = [
    { id: 1, type: 'ts' },
    { id: 2, type: 'encoded' },
    { id: 3, type: 'encoded' },
  ];

  it('Kagami がエンコードした mp4 を先に選ぶ', () => {
    expect(cmTargetFile(files, 3)?.id).toBe(3);
    expect(cmTargetFile(files, undefined)?.id).toBe(2);
  });

  it('TS は使わない', () => {
    expect(cmTargetFile([{ id: 1, type: 'ts' }], 1)).toBeUndefined();
    expect(cmTargetFile(undefined, undefined)).toBeUndefined();
  });
});

describe('recordedCmState', () => {
  const base = { noCm: false, hasTarget: true, awaitingFile: true, isError: false };

  it('NHK は出さない', () => {
    expect(recordedCmState({ ...base, noCm: true, detection: 'pending' })).toBe('none');
  });

  it('mp4 ができるまでは検出を待つ。できる見込みがなければ出さない', () => {
    expect(recordedCmState({ ...base, hasTarget: false, detection: undefined })).toBe('detecting');
    expect(
      recordedCmState({ ...base, hasTarget: false, awaitingFile: false, detection: undefined }),
    ).toBe('none');
  });

  it('mp4 を検出し終えるまで待つ', () => {
    expect(recordedCmState({ ...base, detection: undefined })).toBe('detecting');
    expect(recordedCmState({ ...base, detection: 'pending' })).toBe('detecting');
    expect(recordedCmState({ ...base, detection: 'ready' })).toBe('ready');
    expect(recordedCmState({ ...base, detection: 'failed' })).toBe('failed');
    expect(recordedCmState({ ...base, detection: 'pending', isError: true })).toBe('failed');
  });
});
