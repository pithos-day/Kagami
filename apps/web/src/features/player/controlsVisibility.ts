import { useCallback, useEffect, useRef, useState } from 'react';

/** 操作がなければこの時間で操作部を隠す（再生中だけ） */
const HIDE_MS = 2500;

/** 知らせを出しておく時間 */
const NOTICE_MS = 3000;

/**
 * 操作部を出すか。show で出してから HIDE_MS たつと隠し、hide ですぐ隠す。
 * 止まっているあいだ（paused）は出したままにする
 */
export const useControlsVisibility = (video: HTMLVideoElement, paused: boolean) => {
  const [visible, setVisible] = useState(true);
  const hideTimer = useRef<ReturnType<typeof setTimeout>>(undefined);

  const show = useCallback(() => {
    setVisible(true);
    clearTimeout(hideTimer.current);
    hideTimer.current = setTimeout(() => {
      if (!video.paused) setVisible(false);
    }, HIDE_MS);
  }, [video]);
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
