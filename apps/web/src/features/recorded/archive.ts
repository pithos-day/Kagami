import type { RecordedArchive } from '../../api/kagami/recorded.ts';

/** 保存用のエンコードを試す回数。server の archiveMaxAttempts（apps/server/internal/server/archive.go）と合わせる */
const ARCHIVE_MAX_ATTEMPTS = 3;

/** 保存用のエンコードに失敗して、もう自動ではやり直さないか */
export const archiveGaveUp = (archive: RecordedArchive) =>
  archive.state === 'failed' && (archive.permanent || archive.attempts >= ARCHIVE_MAX_ATTEMPTS);

/** エンコードのやり直しを断る理由 */
export type ArchiveRetryBlock = 'recording' | 'noTs';

/**
 * ファイルの一覧で、まだできていない「MP4 (H.264)」の代わりに出す、保存用のエンコードの状態。
 * - encoding: エンコード中
 * - waiting: 失敗したが、自動でやり直すのを待っている
 * - failed: もう自動ではやり直さない。blocked があれば、やり直しても失敗するので押せない
 */
export type PendingArchive =
  | { state: 'encoding' }
  | { state: 'waiting' }
  | { state: 'failed'; error?: string; blocked?: ArchiveRetryBlock };

/**
 * まだ mp4 がない録画が、これから自動でエンコードされる見込みがあるか。
 * 記録がなければ、エンコードを始めた時刻（archiveSince）より前に終わった録画と、エンコードを切っているときは見込みがない
 */
export const awaitsArchive = (
  archive: RecordedArchive | undefined,
  recorded: { endAt: number },
  archiveSince: number | undefined,
): boolean => {
  if (archive) return !archiveGaveUp(archive);
  return archiveSince !== undefined && recorded.endAt >= archiveSince;
};

/** エンコードをやり直しても失敗する理由（録画中、元の TS がない）。やり直せるなら undefined */
const retryBlock = (recorded: {
  isRecording: boolean;
  videoFiles?: { type: string }[];
}): ArchiveRetryBlock | undefined => {
  if (recorded.isRecording) return 'recording';
  if (!recorded.videoFiles?.some((file) => file.type === 'ts')) return 'noTs';
  return undefined;
};

/**
 * 保存用のエンコードがまだできていなければ、その状態を返す。できていれば（記録がなければ）undefined。
 * やり直せるかは、録画中でないか、元の TS が残っているかで先に判定する（server でも同じことを確かめる）
 */
export const pendingArchive = (
  archive: RecordedArchive | undefined,
  recorded: { isRecording: boolean; videoFiles?: { type: string }[] },
): PendingArchive | undefined => {
  if (!archive || archive.state === 'done') return undefined;
  if (archive.state === 'encoding') return { state: 'encoding' };
  if (!archiveGaveUp(archive)) return { state: 'waiting' };
  return { state: 'failed', error: archive.error, blocked: retryBlock(recorded) };
};
