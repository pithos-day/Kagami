import type {
  ThumbnailCandidate,
  ThumbnailCandidates,
} from '../../api/kagami/thumbnailCandidates.ts';
import { letterOf } from '../../components/LetterSwitch.tsx';
import { createStoredStore } from '../../lib/storedStore.ts';
import { useExperimental } from '../experimental/useExperimental.ts';

/**
 * 録画の一覧のサムネイルの選び方（試験的な機能）。A は EPGStation のサムネイル、B 以降は server が選んだ場面。
 * 並びは server の pickOrder と同じにし、録画によって選べなくても文字はずらさない（見比べられるように）
 */
export const THUMBNAIL_PATTERNS = [
  'current',
  'peak',
  'peakQuality',
  'spoilerSafe',
  'fixedRanges',
  'wholeQuality',
] as const;

export type ThumbnailPattern = (typeof THUMBNAIL_PATTERNS)[number];

/** 選び方の文字（A, B, C...） */
export const patternLetter = (pattern: ThumbnailPattern) =>
  letterOf(THUMBNAIL_PATTERNS.indexOf(pattern));

const isPattern = (value: string | null): value is ThumbnailPattern =>
  (THUMBNAIL_PATTERNS as readonly (string | null)[]).includes(value);

/** 選んでいる選び方。このブラウザだけに覚えておく */
export const thumbnailPatternSetting = createStoredStore<ThumbnailPattern>(
  'kagami.recorded.thumbnailPattern',
  (stored) => (isPattern(stored) ? stored : 'current'),
  (value) => value,
);

/** いまの選び方。試験的な機能を出していなければ undefined（いつもの EPGStation のサムネイルを出す） */
export const useThumbnailPattern = (): ThumbnailPattern | undefined => {
  const experimental = useExperimental();
  const pattern = thumbnailPatternSetting.use();
  return experimental ? pattern : undefined;
};

/**
 * 選び方 pattern で出す場面。
 * - image: 録画ファイルの position 秒の画像を出す
 * - fallback: EPGStation のサムネイルを出し、reason（pending / failed / noComments / noFrames）を添える
 */
export type PatternScene =
  | { kind: 'current' }
  | { kind: 'image'; candidate: ThumbnailCandidate & { position: number } }
  | { kind: 'fallback'; reason: 'pending' | 'failed' | 'noComments' | 'noFrames' };

export const patternScene = (
  pattern: ThumbnailPattern,
  data: ThumbnailCandidates | undefined,
  failed: boolean,
): PatternScene => {
  if (pattern === 'current') return { kind: 'current' };
  if (failed || data?.state === 'failed') return { kind: 'fallback', reason: 'failed' };
  if (data?.state !== 'ready') return { kind: 'fallback', reason: 'pending' };
  const candidate = data.candidates.find((c) => c.key === pattern);
  if (candidate?.position === undefined)
    return { kind: 'fallback', reason: candidate?.unavailable ?? 'noFrames' };
  return { kind: 'image', candidate: { ...candidate, position: candidate.position } };
};

/**
 * 録画ファイルの position 秒の画像。server がコマを採点したのと同じ、再生バーの画像を使う
 * （server が位置をそろえて返すので、丸めずにそのまま使う）
 */
export const sceneImageUrl = (videoFileId: number, position: number) =>
  `/api/play/preview/recorded/${videoFileId}?position=${position}`;
