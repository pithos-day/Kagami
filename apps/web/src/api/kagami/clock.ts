import { type ClockSample, clockOffset } from '../../lib/liveSync.ts';
import { request } from './request.ts';

/** server の時計を聞く回数。往復のいちばん短かった回を使う */
const SAMPLES = 5;
/** 聞き直すまでの時間（端末の時計は少しずつずれる） */
const REFRESH_MS = 10 * 60 * 1000;

let cached: { offset: Promise<number>; at: number } | undefined;

const measure = async (): Promise<number> => {
  const samples: ClockSample[] = [];
  for (let i = 0; i < SAMPLES; i++) {
    const sent = Date.now();
    const { now } = await request<{ now: number }>('/api/kagami/clock');
    samples.push({ sent, server: now, received: Date.now() });
  }
  return clockOffset(samples);
};

/** 端末の時計に足すと server の時計になる量（ミリ秒）。聞けなければ 0（端末の時計をそのまま使う） */
export const serverClockOffset = (): Promise<number> => {
  if (!cached || Date.now() - cached.at > REFRESH_MS) {
    const offset = measure().catch(() => {
      cached = undefined;
      return 0;
    });
    cached = { offset, at: Date.now() };
  }
  return cached.offset;
};
