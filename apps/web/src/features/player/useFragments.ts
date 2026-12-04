import type { Events } from 'hls.js';
import { useEffect, useState } from 'react';
import type { Media } from './HlsVideo.tsx';
import { type Fragment, timedFragments } from './timeline.ts';

// hls.js は再生するときだけ読み込むので、イベント名は値で書く（Hls.Events.LEVEL_UPDATED と同じ）
const LEVEL_UPDATED = 'hlsLevelUpdated' as unknown as Events.LEVEL_UPDATED;

/** hls.js が読んだプレイリストのフラグメント（放送時刻つき） */
export const useFragments = (hls: Media['hls']) => {
  const [fragments, setFragments] = useState<Fragment[]>([]);
  useEffect(() => {
    if (!hls) return;
    const update = () => {
      const level = hls.levels[Math.max(hls.currentLevel, 0)];
      setFragments(level?.details?.fragments ?? []);
    };
    update();
    hls.on(LEVEL_UPDATED, update);
    return () => {
      hls.off(LEVEL_UPDATED, update);
    };
  }, [hls]);
  return timedFragments(fragments);
};
