import { clamp } from './clamp.ts';

/** プレイヤーの音量とミュート。ページを移っても、次に開いたプレイヤーで同じ音量にする */
export type PlayerVolume = { volume: number; muted: boolean };

const KEY = 'kagami.volume';

/** 保存した値を読む。壊れていれば undefined（ブラウザの既定のまま） */
export const parsePlayerVolume = (raw: string | null): PlayerVolume | undefined => {
  if (!raw) return undefined;
  try {
    const value: unknown = JSON.parse(raw);
    if (typeof value !== 'object' || value === null) return undefined;
    const { volume, muted } = value as Record<string, unknown>;
    if (typeof volume !== 'number' || !Number.isFinite(volume)) return undefined;
    return { volume: clamp(volume, 0, 1), muted: muted === true };
  } catch {
    return undefined;
  }
};

const loadPlayerVolume = (): PlayerVolume | undefined => {
  try {
    return parsePlayerVolume(localStorage.getItem(KEY));
  } catch {
    return undefined;
  }
};

/** 音量を変えたときに覚える（保存できなくても、そのプレイヤーの音量は変わっている） */
export const savePlayerVolume = (value: PlayerVolume) => {
  try {
    localStorage.setItem(KEY, JSON.stringify(value));
  } catch {
    // 保存できなければ次のプレイヤーは既定の音量になる
  }
};

/** 覚えている音量を、音を出す要素に付ける */
export const applyPlayerVolume = (element: HTMLMediaElement) => {
  const saved = loadPlayerVolume();
  if (!saved) return;
  element.volume = saved.volume;
  element.muted = saved.muted;
};
