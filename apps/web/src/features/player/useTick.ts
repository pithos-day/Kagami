import { useEffect, useState } from 'react';

/** 再生位置の表示を定期的に更新する（timeupdate は 250ms ごとくらい） */
export const useTick = (video: HTMLVideoElement, ms = 500) => {
  const [, setTick] = useState(0);
  useEffect(() => {
    const id = setInterval(() => setTick((n) => n + 1), ms);
    const update = () => setTick((n) => n + 1);
    video.addEventListener('seeked', update);
    return () => {
      clearInterval(id);
      video.removeEventListener('seeked', update);
    };
  }, [video, ms]);
};
