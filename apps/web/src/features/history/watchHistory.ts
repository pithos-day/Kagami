import type { HistoryTarget } from '../../api/kagami/history.ts';
import { t } from '../../i18n/index.ts';

/** これだけ再生したら（秒）、見たとして記録する */
export const WATCH_THRESHOLD_SEC = 10;
/** 同じ番組・録画を見直したときは、これより間が空いていれば見た時刻を新しくする */
export const RECORD_AGAIN_MS = 30 * 60 * 1000;

/** 同じ番組・録画かを見分けるキー。ライブは番組（チャンネルと開始時刻）、録画は録画 ID で見分ける */
export const historyTargetKey = (target: HistoryTarget) =>
  target.kind === 'recorded'
    ? `recorded:${target.recordedId}`
    : `live:${target.channelId}:${target.programId ?? target.startAt}`;

/**
 * 再生した時間を数える。前回からの再生位置の進みを足す（シークや読み込み直しの飛びは数えない）。
 * 戻り値は数え直した合計
 */
export const addWatched = (
  watched: number,
  previous: number | undefined,
  current: number,
  playing: boolean,
) => {
  if (previous === undefined || !playing) return watched;
  const delta = current - previous;
  // timeupdate は 250ms ごとくらいに来る。3 倍速でも 1 秒くらい。それより大きい飛びはシーク
  return delta > 0 && delta < 2 ? watched + delta : watched;
};

/** 記録したキーと時刻（タブを開いている間）。プレイヤーを作り直しても、何度も記録しない */
const recordedAt = new Map<string, number>();

/** このキーをいま記録するか。するなら記録したことにする */
export const claimRecord = (key: string, now: number, records = recordedAt) => {
  const last = records.get(key);
  if (last !== undefined && now - last < RECORD_AGAIN_MS) return false;
  records.set(key, now);
  return true;
};

/** サムネイルの大きさ（16:9） */
const THUMBNAIL_WIDTH = 320;
const THUMBNAIL_HEIGHT = 180;

/** 映像のいまのフレームを、履歴のサムネイル用の小さな JPEG にする */
export const captureThumbnail = (video: HTMLVideoElement) =>
  new Promise<Blob>((resolve, reject) => {
    if (!video.videoWidth || !video.videoHeight) {
      reject(new Error(t('player.screenshot.noVideo')));
      return;
    }
    const canvas = document.createElement('canvas');
    canvas.width = THUMBNAIL_WIDTH;
    canvas.height = THUMBNAIL_HEIGHT;
    const context = canvas.getContext('2d');
    if (!context) {
      reject(new Error(t('player.screenshot.cannotCreate')));
      return;
    }
    context.drawImage(video, 0, 0, THUMBNAIL_WIDTH, THUMBNAIL_HEIGHT);
    canvas.toBlob(
      (blob) => (blob ? resolve(blob) : reject(new Error(t('player.screenshot.cannotCreate')))),
      'image/jpeg',
      0.8,
    );
  });
