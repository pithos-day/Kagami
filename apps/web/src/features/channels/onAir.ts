import { clamp01 } from '../../lib/clamp.ts';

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
 * channelId のいまの番組のサムネイル。いまの番組が始まる前に取ったものは、前の番組の絵なので出さない。
 * 放送休止中（program なし）も出さない
 */
export const freshThumbnail = <T extends { channelId: number; at: number }>(
  thumbnails: readonly T[] | undefined,
  channelId: number,
  program: Program | undefined,
): T | undefined => {
  if (!program) return undefined;
  return thumbnails?.find((t) => t.channelId === channelId && t.at >= program.startAt);
};

type Channel = { id: number };

/**
 * サイドパネルに並べるチャンネルと、いま放送中の番組。
 * 放送中の番組表にないチャンネルも、本チャンネルなら放送休止中（program なし）として出す。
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
    return filter.isMain(channel.id) ? [{ channel }] : [];
  });
};
