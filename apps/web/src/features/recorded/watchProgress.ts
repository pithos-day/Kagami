import { useQueryClient } from '@tanstack/react-query';
import { useEffect, useRef } from 'react';
import { type RecordedMeta, saveProgress } from '../../api/kagami/recorded.ts';

/** これより前で止めたものは、最初から見直す */
const RESUME_MIN_SEC = 10;
/** 終わりまでこれ以内なら見終わったとみなし、最初から見る */
const RESUME_END_MARGIN_SEC = 60;
/** 再生中に記録する間隔 */
const SAVE_INTERVAL_MS = 10_000;

/** 前回の続きから再生する位置（秒）。続きがなければ 0 */
export const resumePosition = (saved: number | undefined, durationSec: number | undefined) => {
  if (saved === undefined || saved < RESUME_MIN_SEC) return 0;
  if (durationSec !== undefined && saved > durationSec - RESUME_END_MARGIN_SEC) return 0;
  return saved;
};

/**
 * どこまで見たかを記録する。再生中は 10 秒ごと、ページを離れるときにも送る。
 * report には録画の先頭からの再生位置（秒）を渡す
 */
export const useWatchProgress = (recordedId: number) => {
  const client = useQueryClient();
  const latest = useRef<number>(undefined);
  const savedAt = useRef(0);
  const savedPosition = useRef<number>(undefined);

  useEffect(() => {
    const flush = () => {
      const position = latest.current;
      if (position === undefined || position === savedPosition.current) return;
      savedPosition.current = position;
      saveProgress(recordedId, position);
      // 一覧のサムネイルの「どこまで見たか」も合わせる
      client.setQueryData<RecordedMeta>(['recordedMeta'], (meta) =>
        meta ? { ...meta, progress: { ...meta.progress, [recordedId]: position } } : meta,
      );
    };
    const onHide = () => {
      if (document.visibilityState === 'hidden') flush();
    };
    document.addEventListener('visibilitychange', onHide);
    window.addEventListener('pagehide', flush);
    return () => {
      document.removeEventListener('visibilitychange', onHide);
      window.removeEventListener('pagehide', flush);
      flush();
    };
  }, [recordedId, client]);

  return (position: number) => {
    latest.current = position;
    const now = Date.now();
    if (now - savedAt.current < SAVE_INTERVAL_MS) return;
    savedAt.current = now;
    savedPosition.current = position;
    saveProgress(recordedId, position);
  };
};
