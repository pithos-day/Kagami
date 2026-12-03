import { useEffect, useState } from 'react';

/** タブが表示されているか。裏に回ったら再生を止めて、チューナーを空けるのに使う */
export const usePageVisible = () => {
  const [visible, setVisible] = useState(() => document.visibilityState === 'visible');
  useEffect(() => {
    const update = () => setVisible(document.visibilityState === 'visible');
    document.addEventListener('visibilitychange', update);
    return () => document.removeEventListener('visibilitychange', update);
  }, []);
  return visible;
};
