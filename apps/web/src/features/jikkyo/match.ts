/**
 * NX-Jikkyo のどの実況チャンネルのコメントを流すかの判定。
 * NX-Jikkyo はキー局（関東）と BS の実況なので、この地方で見ている番組が
 * キー局で同じ時間に放送している番組と同じときだけ流す（地方独自の番組・遅れネットでは流さない）
 */
import { MINUTE_MS } from '../../lib/time.ts';

export type JikkyoProgram = { title: string; start_at: string; end_at: string };

export type JikkyoChannel = {
  id: string;
  name: string;
  program_present: JikkyoProgram | null;
  program_following: JikkyoProgram | null;
  /** いまの勢い（1 分あたりのコメント数）。実況中のスレッドがなければ null */
  force?: number | null;
};

/** 見ている番組（EPGStation の放送中の番組） */
export type WatchingProgram = {
  name: string;
  startAt: number;
  endAt: number;
  /** GR / BS / CS / SKY */
  channelType: string;
};

/** 同じ番組とみなす開始時刻のずれ。ネット局の番組は同時に始まる */
const START_TOLERANCE_MS = 2 * MINUTE_MS;

/** [字] [デ] [再] などの番組の属性を表す記号 */
const MARKS = /\[[^\]]{1,3}\]|【[^】]{1,3}】|\([字二解再新終]\)/g;

/** 表記ゆれ（全角・半角、記号、空白）をそろえる */
export const normalizeTitle = (title: string) =>
  title.normalize('NFKC').replace(MARKS, '').replace(/\s+/g, ' ').trim().toLowerCase();

/** 局ごとに変わる部分（【】の中の副題、▽▼ 以降の内容紹介）を除いた番組名 */
const coreTitle = (normalized: string) =>
  normalized
    .replace(/【[^】]*】/g, '')
    .replace(/[▽▼◇◆].*$/, '')
    .trim();

const sameTitle = (a: string, b: string) => {
  const x = normalizeTitle(a);
  const y = normalizeTitle(b);
  if (x === y) return true;
  const cx = coreTitle(x);
  return cx.length >= 2 && cx === coreTitle(y);
};

const sameProgram = (watching: WatchingProgram, program: JikkyoProgram) =>
  Math.abs(Date.parse(program.start_at) - watching.startAt) <= START_TOLERANCE_MS &&
  sameTitle(watching.name, program.title);

/** 地上波はキー局（jk1〜jk99）、BS・CS は jk100 以降から探す */
const sameKind = (channelType: string, jikkyoId: string) => {
  const n = Number(jikkyoId.replace(/^jk/, ''));
  if (!Number.isInteger(n)) return false;
  return channelType === 'GR' ? n < 100 : n >= 100;
};

/**
 * 見ている番組と同じ番組をいま放送している実況チャンネル。なければ undefined。
 * NX-Jikkyo の番組情報は少し遅れて切り替わるので、次の番組とも比べる
 */
export const findJikkyoChannel = (
  watching: WatchingProgram,
  channels: readonly JikkyoChannel[],
): JikkyoChannel | undefined =>
  channels.find(
    (c) =>
      sameKind(watching.channelType, c.id) &&
      [c.program_present, c.program_following].some((p) => p && sameProgram(watching, p)),
  );

/** 勢いがこれ以上なら盛り上がっている番組として目立たせる（コメント/分） */
const HOT_FORCE = 100;

/** 放送中の番組表に出す実況の状態 */
export type OnAirJikkyo =
  | { available: true; force: number | null; hot: boolean }
  | { available: false };

/**
 * 放送中の番組表に出す実況の状態。実況の一覧がまだ取れていない（取れなかった）ときは
 * 「実況なし」と区別できないので undefined を返し、何も出さない
 */
export const onAirJikkyo = (
  program: WatchingProgram,
  channels: readonly JikkyoChannel[] | undefined,
): OnAirJikkyo | undefined => {
  if (!channels) return undefined;
  const channel = findJikkyoChannel(program, channels);
  if (!channel) return { available: false };
  const force = channel.force ?? null;
  return { available: true, force, hot: force !== null && force >= HOT_FORCE };
};
