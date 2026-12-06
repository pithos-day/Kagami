import { MINUTE_MS } from '../../lib/time.ts';

/** 番組より録画ファイルがこれ以上短ければ、途中から録画したとみなす */
const LATE_START_MS = MINUTE_MS;

/**
 * 録画ファイルの先頭の放送時刻（ミリ秒）。録画の再生でコメントの時刻を合わせるのに使う。
 * 普通は番組の開始時刻（ファイルは番組より数秒長いだけ）。番組の途中から録画したときは、
 * 番組の終わりまで録ったとみなして、終わりから長さを引く
 */
export const recordingStartAt = (startAt: number, endAt: number, durationSec?: number) => {
  if (durationSec === undefined || !Number.isFinite(durationSec) || durationSec <= 0)
    return startAt;
  const fileMs = durationSec * 1000;
  return fileMs < endAt - startAt - LATE_START_MS ? endAt - fileMs : startAt;
};
