import type { RecordedArchive } from '../../api/kagami/recorded.ts';

/** 保存用のエンコードを試す回数。server の archiveMaxAttempts（apps/server/internal/server/archive.go）と合わせる */
const ARCHIVE_MAX_ATTEMPTS = 3;

/** 保存用のエンコードに失敗して、もう自動ではやり直さないか */
export const archiveGaveUp = (archive: RecordedArchive) =>
  archive.state === 'failed' && (archive.permanent || archive.attempts >= ARCHIVE_MAX_ATTEMPTS);
