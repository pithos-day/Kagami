/** n を min〜max に収める（min > max なら min） */
export const clamp = (n: number, min: number, max: number) => Math.max(min, Math.min(max, n));

/** n を 0〜1 に収める（割合、音量） */
export const clamp01 = (n: number) => clamp(n, 0, 1);
