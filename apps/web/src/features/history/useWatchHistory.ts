import { useEffect, useRef } from 'react';
import {
  type HistoryTarget,
  recordHistory,
  uploadHistoryThumbnail,
  useInvalidateHistory,
} from '../../api/kagami/history.ts';
import {
  addWatched,
  captureThumbnail,
  claimRecord,
  historyTargetKey,
  WATCH_THRESHOLD_SEC,
} from './watchHistory.ts';

/**
 * 視聴履歴に残す。10 秒くらい再生したら番組の情報を送り、そのときのフレームをサムネイルにする。
 * ライブで番組が変わったら（target が変わったら）、次の番組として数え直す
 */
export const useWatchHistory = (video: HTMLVideoElement, target: HistoryTarget | undefined) => {
  const targetRef = useRef(target);
  targetRef.current = target;
  const invalidate = useInvalidateHistory();
  const key = target && historyTargetKey(target);

  // biome-ignore lint/correctness/useExhaustiveDependencies: 番組（key）が変わったときだけ数え直す
  useEffect(() => {
    if (key === undefined) return;
    let watched = 0;
    let previous: number | undefined;
    let done = false;

    const save = async () => {
      const current = targetRef.current;
      if (!current || !claimRecord(key, Date.now())) return;
      try {
        const entry = await recordHistory(current);
        // サムネイルを作れなくても、履歴は残す
        const image = await captureThumbnail(video).catch(() => undefined);
        if (image) await uploadHistoryThumbnail(entry.id, image);
      } catch (error) {
        console.warn('視聴履歴を記録できません', error);
      }
      void invalidate();
    };
    const onTime = () => {
      if (done) return;
      watched = addWatched(watched, previous, video.currentTime, !video.paused && !video.seeking);
      previous = video.currentTime;
      if (watched >= WATCH_THRESHOLD_SEC) {
        done = true;
        void save();
      }
    };
    const onSeeking = () => {
      previous = undefined;
    };
    video.addEventListener('timeupdate', onTime);
    video.addEventListener('seeking', onSeeking);
    return () => {
      video.removeEventListener('timeupdate', onTime);
      video.removeEventListener('seeking', onSeeking);
    };
  }, [video, key]);
};
