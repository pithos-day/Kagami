/**
 * エンコード設定の入力の確かめ。server（store.Encoding.validate）と同じ範囲で、保存する前に画面で断る
 */

import type { Encoding } from '../api/kagami/encoding.ts';
import { t } from '../i18n/index.ts';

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
/** CRF（CPU）と QP（GPU）の範囲 */
export const QUALITY = { min: 1, max: 51 } as const;

const within = (v: number, range: { min: number; max: number }) =>
  Number.isInteger(v) && v >= range.min && v <= range.max;

/** 正しくない項目の説明。空なら保存できる */
export const encodingProblems = (e: Encoding): string[] => {
  const problems: string[] = [];
  const range = (label: string, v: number, r: { min: number; max: number }) => {
    if (!within(v, r)) problems.push(t('encodingProblem.range', { label, min: r.min, max: r.max }));
  };
  for (const q of e.live.qualities) {
    range(t('encodingProblem.liveVideo', { name: q.name }), q.videoBitrateKbps, VIDEO_BITRATE);
    range(t('encodingProblem.liveAudio', { name: q.name }), q.audioBitrateKbps, AUDIO_BITRATE);
  }
  // 使わない方（GPU なら CRF、CPU なら QP）も保存するので、どちらも確かめる
  range(t('encodingProblem.crf'), e.archive.crf, QUALITY);
  range(t('encodingProblem.qp'), e.archive.qp, QUALITY);
  range(t('encodingProblem.archiveAudio'), e.archive.audioBitrateKbps, AUDIO_BITRATE);
  range(t('encodingProblem.subAudio'), e.archive.subAudioBitrateKbps, AUDIO_BITRATE);
  return problems;
};

/** 値が同じか（オブジェクトと配列は中身で比べる） */
const same = (a: unknown, b: unknown): boolean => {
  if (Object.is(a, b)) return true;
  if (typeof a !== 'object' || typeof b !== 'object' || a === null || b === null) return false;
  const ka = Object.keys(a);
  const kb = Object.keys(b);
  return (
    ka.length === kb.length &&
    ka.every((k) => same((a as Record<string, unknown>)[k], (b as Record<string, unknown>)[k]))
  );
};

/** 2 つの設定が同じか（保存した設定が transcoder に反映済みかを見る） */
export const sameEncoding = (a: Encoding, b: Encoding) => same(a, b);
