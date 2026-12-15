import { type ClockSample, clockOffset } from '../../lib/tvSync.ts';
import { request } from './request.ts';

/** server の時計を聞く回数。往復のいちばん短かった回を使う */
const SAMPLES = 5;
/** 聞き直すまでの時間（端末の時計は少しずつずれる） */
const REFRESH_MS = 10 * 60 * 1000;

let cached: { offset: Promise<number | undefined>; at: number } | undefined;

const measure = async (): Promise<number> => {
  const samples: ClockSample[] = [];
  for (let i = 0; i < SAMPLES; i++) {
    const sent = Date.now();
    const { now } = await request<{ now: number }>('/api/kagami/clock');
    samples.push({ sent, server: now, received: Date.now() });
  }
  return clockOffset(samples);
};

/**
 * 端末の時計に足すと server の時計になる量（ミリ秒）。聞けなければ undefined
 * （時計がずれたまま TV と合わせると、合わない位置に寄せてしまうので、合わせるのをやめる）
 */
export const serverClockOffset = (): Promise<number | undefined> => {
  if (!cached || Date.now() - cached.at > REFRESH_MS) {
    const offset = measure().catch(() => {
      cached = undefined;
      return undefined;
    });
    cached = { offset, at: Date.now() };
  }
  return cached.offset;
};
