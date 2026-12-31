import { clamp01 } from '../../lib/clamp.ts';
import { MINUTE_MS } from '../../lib/time.ts';

type Program = { startAt: number; endAt: number };

/**
 * いま放送中の番組。番組表（/schedules/broadcasting）はサーバーが放送中と判断した番組を返すので、
 * 手元の時刻とずれていてもチャンネルを一覧から消さない。
 * - 取得したあとに終わり、次の番組がまだ取れていないときは、最後に始まった番組
 * - 再取得で次の番組が取れたが、手元の時刻（30 秒ごとに進む）がまだ追いついていないときは、一番早く始まる番組
 */
export const onAirProgram = <P extends Program>(
  programs: readonly P[],
  now: number,
): P | undefined => {
  const byStart = [...programs].sort((a, b) => a.startAt - b.startAt);
  const started = byStart.filter((p) => p.startAt <= now);
  return started.find((p) => now < p.endAt) ?? started.at(-1) ?? byStart[0];
};

/** 番組の進み具合（0〜1）。終わった番組は 1 で止める */
export const programProgress = (program: Program, now: number): number =>
  clamp01((now - program.startAt) / (program.endAt - program.startAt));

/**
 * 次に番組が終わる時刻。データを取ったあとに終わる番組のうち一番早いもの。
 * この時刻を過ぎたら再取得して次の番組を取る。なければ undefined
 */
export const nextProgramEnd = (programs: readonly Program[], fetchedAt: number) =>
  programs.reduce<number | undefined>(
    (earliest, p) =>
      p.endAt > fetchedAt && (earliest === undefined || p.endAt < earliest) ? p.endAt : earliest,
    undefined,
  );

/**
 * 番組が始まってから、サムネイルを出すまでの時間。始まった直後は CM やオープニングになりやすいので、少したってから取ったものを出す。
 * server の liveThumbnailSettle と同じ（server はこの時刻に合わせて取り直す）
 */
export const THUMBNAIL_SETTLE_MS = 2 * MINUTE_MS;

type Thumbnail = { channelId: number; at: number };
/**
 * チャンネルに出しているサムネイル。programStartAt は、それをその番組の 1 枚として選んだ番組の開始時刻。
 * ないものは仮に出しているもの（前の番組の絵や、始まった直後の絵）で、番組の 1 枚が届いたら差し替える
 */
export type PinnedThumbnail<T extends Thumbnail> = { thumbnail: T; programStartAt?: number };

/**
 * チャンネルごとに出すサムネイルを決め直す（チャンネル ID → 出すもの）。
 * サムネイルは 1 分ごとに取り直されるが、絵が頻繁に変わると落ち着かないので、番組ごとに 1 枚に固定する。
 * - 番組の 1 枚は、番組が始まって THUMBNAIL_SETTLE_MS たってから取ったもの。選んだら、その番組のあいだは変えない
 * - 番組が変わっても、新しい番組の 1 枚が届くまでは前に出していたもの（pinned）のままにする
 * - ページを開いたときにまだ番組の 1 枚がなければ、届いているものを仮に出しておく
 * 放送休止中（番組なし）のチャンネルには出さない
 */
export const pinThumbnails = <T extends Thumbnail>(
  pinned: ReadonlyMap<number, PinnedThumbnail<T>>,
  thumbnails: readonly T[] | undefined,
  programs: readonly { channelId: number; startAt: number }[],
): Map<number, PinnedThumbnail<T>> => {
  const next = new Map<number, PinnedThumbnail<T>>();
  for (const { channelId, startAt } of programs) {
    const current = pinned.get(channelId);
    if (current?.programStartAt === startAt) {
      next.set(channelId, current);
      continue;
    }
    const latest = thumbnails?.find((t) => t.channelId === channelId);
    if (latest && latest.at >= startAt + THUMBNAIL_SETTLE_MS) {
      next.set(channelId, { thumbnail: latest, programStartAt: startAt });
    } else if (current) {
      next.set(channelId, current);
    } else if (latest) {
      next.set(channelId, { thumbnail: latest });
    }
  }
  return next;
};

type Channel = { id: number };

/**
 * サイドパネルに並べるチャンネルと、いま放送中の番組。
 * 放送中の番組表にないチャンネルも、本チャンネルなら（隠していなければ）放送休止中（program なし）として出す。
 * 並びはチャンネル一覧の順。チャンネル一覧がまだ取れていなければ放送中の番組表だけで並べる
 */
export const onAirItems = <C extends Channel, P extends Program>(
  broadcasting: readonly { channel: C; programs: readonly P[] }[],
  channels: readonly C[] | undefined,
  now: number,
  filter: { isShown: (id: number) => boolean; isMain: (id: number) => boolean },
): { channel: C; program?: P }[] => {
  const onAir = new Map(
    broadcasting.flatMap(({ channel, programs }) => {
      const program = onAirProgram(programs, now);
      return program ? [[channel.id, { channel, program }] as const] : [];
    }),
  );
  if (!channels) return [...onAir.values()].filter(({ channel }) => filter.isShown(channel.id));
  return channels.flatMap((channel) => {
    const item = onAir.get(channel.id);
    if (item) return filter.isShown(channel.id) ? [item] : [];
    return filter.isMain(channel.id) && filter.isShown(channel.id) ? [{ channel }] : [];
  });
};
