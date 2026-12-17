import type { TvTransport } from '../api/kagami/tvs.ts';
import { clamp } from './clamp.ts';
import { settingDefaults } from './settingDefaults.ts';

/**
 * 手元の画面（リモコンのプレビュー）で、TV と同じ場面を流すための計算。
 * TV は再生位置（放送時刻）を、読んだときの server の時計（at）と一緒に知らせる。手元は自分の時計を server の時計に
 * 直して TV のいまの位置を見積もり、そこへ寄せる。少しのずれは再生の速さを少しだけ変えて詰め、大きくずれたら飛ぶ。
 * 開いた直後など、飛ぶ先をまだ読み込んでいなければ飛ばずに待つ（固定の遅れに合わせると、そこがまだなくて繰り返してしまった）
 */

/** ずれがこれ以内なら、そろっているとみなして普通の速さで流す */
const SYNCED_MS = 40;
/** ずれがこれより大きければ、速さを変えずに飛ぶ */
const SEEK_MS = 1500;
/** 速さの変え方。ずれ 1 秒あたりの速さの変え幅と、変え幅の上限 */
const RATE_GAIN = 0.5;
const MAX_RATE_CHANGE = 0.05;

/**
 * いま TV の画面に映っている場面の放送時刻（ミリ秒）。serverNow は手元の時計を server の時計に直した、いまの時刻。
 * delay は TV の映像が画面に出るまでの遅れ（TV の外観設定）。止まっている・再生していないときは報告の位置のまま。
 * server の時計の時刻（at）がない報告からは見積もれないので undefined
 */
export const tvWallNow = (
  t: Pick<TvTransport, 'wall' | 'at' | 'paused'>,
  serverNow: number,
  playing: boolean,
  delay = 0,
): number | undefined => {
  if (t.at === undefined) return undefined;
  if (t.paused || !playing) return t.wall;
  return t.wall + Math.max(0, serverNow - t.at) - delay;
};

/** 再生の速さ。local が target より ahead ミリ秒先なら遅く、後ろなら速くする（変え幅には上限がある） */
const rateFor = (ahead: number) => {
  if (Math.abs(ahead) <= SYNCED_MS) return 1;
  const change = clamp((ahead / 1000) * RATE_GAIN, -MAX_RATE_CHANGE, MAX_RATE_CHANGE);
  return Math.round((1 - change) * 1000) / 1000;
};

export type SyncAction =
  /** 放送時刻 wall へ飛ぶ */
  | { kind: 'seek'; wall: number }
  /** 飛ぶ先をまだ読み込んでいないので、普通の速さで待つ */
  | { kind: 'wait' }
  /** 再生の速さを rate にする */
  | { kind: 'rate'; rate: number };

/**
 * 手元の再生位置 local を、TV の位置 target へどう寄せるか。local が先なら遅く、後ろなら速く流す。
 * available は手元で再生できる区間（放送時刻）で、大きくずれたときはその中なら飛ぶ
 */
export const syncAction = (
  local: number,
  target: number,
  available: readonly { from: number; to: number }[],
): SyncAction => {
  const ahead = local - target;
  if (Math.abs(ahead) > SEEK_MS) {
    return isAvailable(available, target) ? { kind: 'seek', wall: target } : { kind: 'wait' };
  }
  return { kind: 'rate', rate: rateFor(ahead) };
};

const isAvailable = (available: readonly { from: number; to: number }[], wall: number) =>
  available.some((r) => r.from <= wall && wall <= r.to);

/** 飛んで再生が始まってから、これだけのあいだは飛ばずに速さだけで寄せる（読み込みで遅れても飛び続けない） */
const SETTLE_MS = 3000;
/** 飛んだすぐあとでも、これより離れていれば飛ぶ（TV でシークしたなど） */
const WILD_MS = 10_000;
/** TV が止まっているとき、これより離れていたら TV の位置へ動く */
const HELD_SEEK_MS = 300;

/** 手元の画面が TV を追いかける状態。飛ぶのにかかった時間を覚え、次に飛ぶときはその分だけ先へ飛ぶ */
export type FollowState = {
  /** 飛んでから、まだ再生できるようになっていない。飛んだ時刻（手元の時計） */
  seekingSince?: number;
  /** 飛んだあと再生できるようになった時刻（手元の時計） */
  settledAt?: number;
  /** 最後に飛んだとき、再生できるようになるまでにかかった時間（ミリ秒） */
  seekLatency: number;
};

export const initialFollowState: FollowState = { seekLatency: 0 };

export type FollowAction =
  /** 読み込み中なので何もしない */
  | { kind: 'hold' }
  /** TV が止まっているので止める。seek があればそこへ動く */
  | { kind: 'pause'; seek?: number }
  | SyncAction;

/**
 * 手元の画面を TV に寄せる 1 回分。local・target は手元と TV の再生位置（放送時刻）、now は手元の時計。
 * - 読み込み中（ready でない）は何もしない。飛んだあとなら、再生できるまでにかかった時間を測る
 * - TV が止まっている・再生していない（tvHeld）なら止めて、TV の位置に合わせる
 * - 飛んで再生できるようになってからしばらくは、飛ばずに速さだけで寄せる
 * - 飛ぶときは、前に飛んだときにかかった時間の分だけ先へ飛ぶ（着いたときに TV がいる位置）
 */
export const followStep = (
  input: {
    local: number;
    target: number;
    available: readonly { from: number; to: number }[];
    tvHeld: boolean;
    ready: boolean;
    now: number;
  },
  state: FollowState,
): { action: FollowAction; state: FollowState } => {
  const { local, target, available, tvHeld, ready, now } = input;
  if (!ready) return { action: { kind: 'hold' }, state };
  let next = state;
  if (state.seekingSince !== undefined) {
    next = { seekLatency: now - state.seekingSince, settledAt: now };
  }
  const ahead = local - target;
  if (tvHeld) {
    const seek =
      Math.abs(ahead) > HELD_SEEK_MS && isAvailable(available, target) ? target : undefined;
    return { action: { kind: 'pause', seek }, state: next };
  }
  const settling = next.settledAt !== undefined && now - next.settledAt < SETTLE_MS;
  if (settling && Math.abs(ahead) < WILD_MS) {
    return { action: { kind: 'rate', rate: rateFor(ahead) }, state: next };
  }
  const action = syncAction(local, target, available);
  if (action.kind !== 'seek') return { action, state: next };
  const ahead2 = target + next.seekLatency;
  const wall = isAvailable(available, ahead2) ? ahead2 : target;
  return { action: { kind: 'seek', wall }, state: { ...next, seekingSince: now } };
};

/** server の時計を聞いた 1 回分。sent・received は端末の時計で聞いた・返ってきた時刻、server はそのときの server の時計 */
export type ClockSample = { sent: number; server: number; received: number };

/**
 * 端末の時計に足すと server の時計になる量（ミリ秒）。往復のいちばん短かった回を使い、
 * server が答えたのは往復の真ん中とみなす。聞けていなければ 0
 */
export const clockOffset = (samples: readonly ClockSample[]): number => {
  let best: ClockSample | undefined;
  for (const s of samples) {
    if (!best || s.received - s.sent < best.received - best.sent) best = s;
  }
  return best ? best.server - (best.sent + best.received) / 2 : 0;
};

/** TV の映像の遅れ（ミリ秒）。TV の外観設定に保存した文字列から読み、なければ・壊れていれば既定 */
export const parseSyncDelay = (stored: string | undefined | null): number => {
  const n = Number(stored);
  return stored != null && stored !== '' && Number.isInteger(n)
    ? n
    : settingDefaults['kagami.tv.syncDelay'];
};
