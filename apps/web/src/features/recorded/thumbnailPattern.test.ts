import { describe, expect, it } from 'vitest';
import type { ThumbnailCandidates } from '../../api/kagami/thumbnailCandidates.ts';
import { patternLetter, patternScene, THUMBNAIL_PATTERNS } from './thumbnailPattern.ts';

describe('patternLetter', () => {
  it('A から順に付ける', () => {
    expect(THUMBNAIL_PATTERNS.map(patternLetter).join('')).toBe('ABCDEF');
  });
});

describe('patternScene', () => {
  const ready: ThumbnailCandidates = {
    state: 'ready',
    source: 'preview',
    candidates: [
      { key: 'peak', position: 597, wallTime: 1 },
      { key: 'spoilerSafe', unavailable: 'noComments' },
    ],
  };

  it('A は EPGStation のサムネイル', () => {
    expect(patternScene('current', undefined, false)).toEqual({ kind: 'current' });
  });

  it('選んだ場面があれば、その位置の画像', () => {
    expect(patternScene('peak', ready, false)).toMatchObject({
      kind: 'image',
      candidate: { position: 597 },
    });
  });

  it('選べなかった選び方は、理由を添えて EPGStation のサムネイル', () => {
    expect(patternScene('spoilerSafe', ready, false)).toEqual({
      kind: 'fallback',
      reason: 'noComments',
    });
    // server が返さなかった選び方
    expect(patternScene('wholeQuality', ready, false)).toEqual({
      kind: 'fallback',
      reason: 'noFrames',
    });
  });

  it('選んでいる途中と失敗', () => {
    expect(patternScene('peak', undefined, false)).toEqual({ kind: 'fallback', reason: 'pending' });
    expect(patternScene('peak', { state: 'pending' }, false)).toEqual({
      kind: 'fallback',
      reason: 'pending',
    });
    expect(patternScene('peak', undefined, true)).toEqual({ kind: 'fallback', reason: 'failed' });
    expect(patternScene('peak', { state: 'failed', error: 'x' }, false)).toEqual({
      kind: 'fallback',
      reason: 'failed',
    });
  });
});
