import { useEffect, useState } from 'react';

/** value が delay ミリ秒変わらなくなってから返す値を更新する */
export const useDebounced = <T>(value: T, delay = 400): T => {
  const [debounced, setDebounced] = useState(value);
  useEffect(() => {
    const id = setTimeout(() => setDebounced(value), delay);
    return () => clearTimeout(id);
  }, [value, delay]);
  return debounced;
};
