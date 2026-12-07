import { describe, expect, it } from 'vitest';
import type { Encoding } from '../api/kagami/encoding.ts';
import { encodingProblems, sameEncoding } from './encodingSettings.ts';

const defaults = (): Encoding => ({
  profile: 'high',
  deinterlace: 'yadif',
  live: {
    preset: 'veryfast',
    qualities: [
      { name: '1080p', videoBitrateKbps: 6000, audioBitrateKbps: 192 },
      { name: '720p', videoBitrateKbps: 3000, audioBitrateKbps: 192 },
      { name: '480p', videoBitrateKbps: 1200, audioBitrateKbps: 128 },
    ],
  },
  archive: { preset: 'medium', crf: 23, audioBitrateKbps: 192, subAudioBitrateKbps: 128 },
});

describe('encodingProblems', () => {
  it('既定の設定は保存できる', () => {
    expect(encodingProblems(defaults())).toEqual([]);
  });

  it('範囲の外や空の値を理由つきで断る', () => {
    const e = defaults();
    e.live.qualities[0].videoBitrateKbps = 50;
    e.archive.crf = Number.NaN;
    e.archive.subAudioBitrateKbps = 1.5;
    expect(encodingProblems(e)).toEqual([
      '1080p の映像のビットレートは 100〜50000 の整数にしてください',
      'CRF（品質）は 1〜51 の整数にしてください',
      '副音声のビットレートは 32〜512 の整数にしてください',
    ]);
  });
});

describe('sameEncoding', () => {
  it('値が 1 つでも違えば違う', () => {
    expect(sameEncoding(defaults(), defaults())).toBe(true);
    const e = defaults();
    e.live.qualities[2].audioBitrateKbps = 96;
    expect(sameEncoding(defaults(), e)).toBe(false);
  });
});
