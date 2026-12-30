type Channel = { id: number; name: string; hasLogoData: boolean; channelType: string };
type DaySchedule<P> = readonly { channel: Channel; programs: readonly P[] }[];

/**
 * 日ごとの番組表をチャンネルごとにまとめる。チャンネルは最初に出てきた順に並べる。
 * まだ取れていない日（undefined）は飛ばす
 */
export const mergeSchedules = <P extends { id: number }>(
  schedules: readonly (DaySchedule<P> | undefined)[],
) => {
  const channels: Channel[] = [];
  const programsByChannel = new Map<number, Map<number, P>>();
  for (const schedule of schedules) {
    for (const { channel, programs } of schedule ?? []) {
      let byId = programsByChannel.get(channel.id);
      if (!byId) {
        byId = new Map();
        programsByChannel.set(channel.id, byId);
        channels.push({
          id: channel.id,
          name: channel.name,
          hasLogoData: channel.hasLogoData,
          channelType: channel.channelType,
        });
      }
      // 日をまたぐ番組は両方の日に入っているので、ID でまとめる
      for (const program of programs) byId.set(program.id, program);
    }
  }
  return { channels, programsByChannel };
};
