import type { RecordedArchive } from '../../api/kagami/recorded.ts';
import { MINUTE_MS } from '../../lib/time.ts';

/** 録画ファイルの先頭が番組の開始からこれ以上遅れていれば、途中から録画したとみなす */
const LATE_START_MS = MINUTE_MS;

/**
 * 録画ファイルの先頭の放送時刻（ミリ秒）の見積もり。
 * 普通は番組の開始時刻（ファイルは番組より数秒長いだけ）。番組の途中から録画したときは、
 * 番組の終わりまで録ったとみなして、終わりから長さを引く。
 * 録画中なら recordingAt（長さを測った時刻）が録画の終わりなので、そこから長さを引く
 */
export const recordingStartAt = (
  startAt: number,
  endAt: number,
  durationSec?: number,
  recordingAt?: number,
) => {
  if (durationSec === undefined || !Number.isFinite(durationSec) || durationSec <= 0)
    return startAt;
  const fileMs = durationSec * 1000;
  if (recordingAt !== undefined) {
    const start = recordingAt - fileMs;
    return start - startAt < LATE_START_MS ? startAt : start;
  }
  return fileMs < endAt - startAt - LATE_START_MS ? endAt - fileMs : startAt;
};

/**
 * 再生する録画ファイルの先頭の放送時刻（ミリ秒）。録画の再生でコメントや時刻を合わせるのに使う（server の fileStartAt と同じ）。
 * エンコードのときに記録した時刻があればそれを、なければ recordingStartAt の見積もりを使う。
 * 番組の途中から始まった録画に視聴した分を足した mp4 は、TS より前から始まるので、ファイルごとに分ける
 */
export const fileStartAt = (
  recorded: { startAt: number; endAt: number },
  fileId: number | undefined,
  archive:
    | Pick<RecordedArchive, 'tsVideoFileId' | 'encodedVideoFileId' | 'tsStartAt' | 'encodedStartAt'>
    | undefined,
  durationSec?: number,
  /** 録画中なら、長さを測った時刻（ミリ秒） */
  recordingAt?: number,
) => {
  if (archive && fileId !== undefined) {
    if (fileId === archive.encodedVideoFileId && archive.encodedStartAt)
      return archive.encodedStartAt;
    if (fileId === archive.tsVideoFileId && archive.tsStartAt) return archive.tsStartAt;
  }
  return recordingStartAt(recorded.startAt, recorded.endAt, durationSec, recordingAt);
};

/** 番組の途中から録れた録画ファイルか（server の startedLate と同じ） */
export const startedLate = (startAt: number, fileStart: number) =>
  fileStart - startAt >= LATE_START_MS;
