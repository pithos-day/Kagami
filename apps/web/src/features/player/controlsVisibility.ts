import { useCallback, useEffect, useRef, useState } from 'react';

/** 操作がなければこの時間で操作部を隠す（再生中だけ） */
const HIDE_MS = 2500;

/** 知らせを出しておく時間 */
const NOTICE_MS = 3000;

/**
 * 操作部を出すか。show で出してから HIDE_MS たつと隠し、hide ですぐ隠す。
 * 止まっているあいだ（paused）は出したままにする。isPaused は隠す時点の止まっているかで、
 * 描き直しを待たずに読めるもの（video.paused など）を渡す
 */
export const useControlsVisibility = (paused: boolean, isPaused: () => boolean = () => paused) => {
  const [visible, setVisible] = useState(true);
  const hideTimer = useRef<ReturnType<typeof setTimeout>>(undefined);
  // 描くたびに新しい関数が来ても show を作り直さない（作り直すと隠すまでの時間が延び続ける）
  const latestIsPaused = useRef(isPaused);
  latestIsPaused.current = isPaused;

  const show = useCallback(() => {
    setVisible(true);
    clearTimeout(hideTimer.current);
    hideTimer.current = setTimeout(() => {
      if (!latestIsPaused.current()) setVisible(false);
    }, HIDE_MS);
  }, []);
  const hide = () => {
    clearTimeout(hideTimer.current);
    setVisible(false);
  };
  useEffect(() => () => clearTimeout(hideTimer.current), []);
  useEffect(() => {
    if (paused) setVisible(true);
    else show();
  }, [paused, show]);

  return { visible, show, hide };
};

/** 映像の上にしばらくだけ出す知らせ。flash で出し、NOTICE_MS たつと消す */
export const useFlashNotice = () => {
  const [notice, setNotice] = useState<string>();
  const timer = useRef<ReturnType<typeof setTimeout>>(undefined);
  const flash = (message: string) => {
    setNotice(message);
    clearTimeout(timer.current);
    timer.current = setTimeout(() => setNotice(undefined), NOTICE_MS);
  };
  useEffect(() => () => clearTimeout(timer.current), []);
  return [notice, flash] as const;
};
