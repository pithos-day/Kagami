/** 番組表の放送中の番組（useBroadcasting）のうち、判定に使うところ */
type Broadcasting = {
  channel: { id: number };
  programs: { name: string; startAt: number; endAt: number }[];
}[];

/** 停波している時間の番組名。放送局は番組表に「放送休止」などの番組として載せる */
const OFF_AIR = /放送休止|停波/;

/**
 * 番組表で channelId が now に放送休止なら、その終わりの時刻を返す。
 * 休止中は電波が止まっていて受信できないので、測れない理由として出す。
 * 番組表がまだないか、休止の番組が見つからなければ undefined（測ってみる）
 */
export const offAirUntil = (
  broadcasting: Broadcasting | undefined,
  channelId: number,
  now: number,
): number | undefined => {
  const programs = broadcasting?.find((s) => s.channel.id === channelId)?.programs ?? [];
  const current = programs.find((p) => p.startAt <= now && now < p.endAt);
  return current && OFF_AIR.test(current.name) ? current.endAt : undefined;
};
