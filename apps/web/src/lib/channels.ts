/** サブチャンネルの判定。同じ物理チャンネルのテレビサービスのうち、サービス ID が一番小さいものを本チャンネルとする */

type Service = {
  id: number;
  serviceId: number;
  channelType: string;
  channel: string;
  type?: number;
};

/** 本チャンネルの ID。テレビ以外（ワンセグ・データ放送）は含めない */
export const mainChannelIds = (channels: readonly Service[]): Set<number> => {
  const main = new Map<string, Service>();
  for (const channel of channels) {
    if (channel.type !== 1) continue;
    const key = `${channel.channelType}:${channel.channel}`;
    const current = main.get(key);
    if (!current || channel.serviceId < current.serviceId) main.set(key, channel);
  }
  return new Set([...main.values()].map((channel) => channel.id));
};
