/**
 * エンコード設定の入力の確かめ。server（store.Encoding.validate）と同じ範囲で、保存する前に画面で断る
 */

import type { Encoding } from '../api/kagami/encoding.ts';

export const PROFILES = ['high', 'main'] as const;
export const DEINTERLACES = ['yadif', 'bwdif', 'none'] as const;
export const PRESETS = [
  'ultrafast',
  'superfast',
  'veryfast',
  'faster',
  'fast',
  'medium',
  'slow',
  'slower',
  'veryslow',
] as const;

export const VIDEO_BITRATE = { min: 100, max: 50000 } as const;
export const AUDIO_BITRATE = { min: 32, max: 512 } as const;
export const CRF = { min: 1, max: 51 } as const;

const within = (v: number, range: { min: number; max: number }) =>
  Number.isInteger(v) && v >= range.min && v <= range.max;

/** 正しくない項目の説明。空なら保存できる */
export const encodingProblems = (e: Encoding): string[] => {
  const problems: string[] = [];
  const range = (label: string, v: number, r: { min: number; max: number }) => {
    if (!within(v, r)) problems.push(`${label}は ${r.min}〜${r.max} の整数にしてください`);
  };
  for (const q of e.live.qualities) {
    range(`${q.name} の映像のビットレート`, q.videoBitrateKbps, VIDEO_BITRATE);
    range(`${q.name} の音声のビットレート`, q.audioBitrateKbps, AUDIO_BITRATE);
  }
  range('CRF（品質）', e.archive.crf, CRF);
  range('保存用の音声のビットレート', e.archive.audioBitrateKbps, AUDIO_BITRATE);
  range('副音声のビットレート', e.archive.subAudioBitrateKbps, AUDIO_BITRATE);
  return problems;
};

/** 2 つの設定が同じか（保存した設定が transcoder に反映済みかを見る） */
export const sameEncoding = (a: Encoding, b: Encoding) =>
  a.profile === b.profile &&
  a.deinterlace === b.deinterlace &&
  a.live.preset === b.live.preset &&
  a.live.qualities.length === b.live.qualities.length &&
  a.live.qualities.every((q, i) => {
    const other = b.live.qualities[i];
    return (
      q.name === other.name &&
      q.videoBitrateKbps === other.videoBitrateKbps &&
      q.audioBitrateKbps === other.audioBitrateKbps
    );
  }) &&
  a.archive.preset === b.archive.preset &&
  a.archive.crf === b.archive.crf &&
  a.archive.audioBitrateKbps === b.archive.audioBitrateKbps &&
  a.archive.subAudioBitrateKbps === b.archive.subAudioBitrateKbps;
