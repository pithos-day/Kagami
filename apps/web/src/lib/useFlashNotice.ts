import { useCallback, useEffect, useRef, useState } from 'react';

/** 知らせを出しておく時間の既定 */
const NOTICE_MS = 3000;

/** しばらくだけ出す知らせ。flash で出し、durationMs たつと消す。flash は描き直しても同じ関数のまま */
export const useFlashNotice = (durationMs = NOTICE_MS) => {
  const [notice, setNotice] = useState<string>();
  const timer = useRef<ReturnType<typeof setTimeout>>(undefined);
  const flash = useCallback(
    (message: string) => {
      setNotice(message);
      clearTimeout(timer.current);
      timer.current = setTimeout(() => setNotice(undefined), durationMs);
    },
    [durationMs],
  );
  useEffect(() => () => clearTimeout(timer.current), []);
  return [notice, flash] as const;
};
