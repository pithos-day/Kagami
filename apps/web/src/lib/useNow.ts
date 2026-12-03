import { useEffect, useState } from 'react';

/** 現在時刻を interval ごとに更新して返す */
export const useNow = (interval = 60 * 1000): number => {
  const [now, setNow] = useState(() => Date.now());
  useEffect(() => {
    const id = setInterval(() => setNow(Date.now()), interval);
    return () => clearInterval(id);
  }, [interval]);
  return now;
};
