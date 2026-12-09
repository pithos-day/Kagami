import { describe, expect, it } from 'vitest';
import type { CmLibraryEntry } from '../api/kagami/cmLibrary.ts';
import { arrangeCmLibrary, countVerdicts, nextCmToReview } from './cmLibrary.ts';

const entry = (
  id: string,
  programs: number,
  airings: number,
  lastAiredAt: number,
  verdict: CmLibraryEntry['verdict'] = '',
  duration = 15,
): CmLibraryEntry => ({
  id,
  duration,
  programs: Array.from({ length: programs }, (_, i) => `番組${i}`),
  networks: [32694],
  airings,
  firstAiredAt: 0,
  lastAiredAt,
  verdict,
  origin: { recordedId: 1, videoFileId: 1, channelId: 1, programName: '', start: 0, end: 15 },
  padding: 1,
  hasVideo: true,
  createdAt: 0,
});

const entries = [
  entry('a', 1, 1, 400),
  entry('b', 3, 3, 100),
  entry('c', 3, 5, 200),
  entry('d', 2, 9, 300, 'cm'),
  entry('e', 1, 2, 500, 'notCm'),
];

describe('arrangeCmLibrary', () => {
  it('流れた番組の多い順、同じなら回数の多い順に並べる', () => {
    expect(arrangeCmLibrary(entries, 'all', 'frequent').map((e) => e.id)).toEqual([
      'c',
      'b',
      'd',
      'e',
      'a',
    ]);
  });

  it('最後に流れた新しい順に並べる', () => {
    expect(arrangeCmLibrary(entries, 'all', 'recent').map((e) => e.id)).toEqual([
      'e',
      'a',
      'd',
      'c',
      'b',
    ]);
  });

  it('長い順・短い順に並べ、同じ長さなら最後に流れた新しい順にする', () => {
    const mixed = [
      entry('a', 1, 1, 100, '', 30),
      entry('b', 1, 1, 200, '', 120.1),
      entry('c', 1, 1, 300, '', 15),
      entry('d', 1, 1, 400, '', 2.5),
      entry('e', 1, 1, 500, '', 15),
    ];
    expect(arrangeCmLibrary(mixed, 'all', 'longest').map((e) => e.id)).toEqual([
      'b',
      'a',
      'e',
      'c',
      'd',
    ]);
    expect(arrangeCmLibrary(mixed, 'all', 'shortest').map((e) => e.id)).toEqual([
      'd',
      'e',
      'c',
      'a',
      'b',
    ]);
  });

  it('判定で絞り込む', () => {
    expect(arrangeCmLibrary(entries, '', 'frequent').map((e) => e.id)).toEqual(['c', 'b', 'a']);
    expect(arrangeCmLibrary(entries, 'notCm', 'frequent').map((e) => e.id)).toEqual(['e']);
  });
});

it('判定ごとの数', () => {
  expect(countVerdicts(entries)).toEqual({ '': 3, cm: 1, notCm: 1 });
});

describe('nextCmToReview', () => {
  const shown = [entry('a', 3, 3, 1), entry('b', 2, 2, 1), entry('c', 1, 1, 1)];

  it('判定した CM の次を見る', () => {
    expect(nextCmToReview(shown, 'a')?.id).toBe('b');
    expect(nextCmToReview(shown, 'b')?.id).toBe('c');
  });

  it('最後と、一覧にない CM なら閉じる', () => {
    expect(nextCmToReview(shown, 'c')).toBeUndefined();
    expect(nextCmToReview(shown, 'x')).toBeUndefined();
  });
});
