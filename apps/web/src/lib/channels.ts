/**
 * サブチャンネルと放送波の判定。
 * 地上波は 1 つの物理チャンネルを 1 つの局が使うので、サービス ID が一番小さいもの以外はサブチャンネル。
 * BS/CS は 1 つの物理チャンネル（トランスポンダ）に別々の局が同居するので、テレビのサービスはどれも本チャンネルとして扱う
 */

import { settingDefaults } from './settingDefaults.ts';

type Service = {
  id: number;
  serviceId: number;
  channelType: string;
  channel: string;
  type?: number;
};

/** 放送波。番組表に並べる順 */
export const WAVES = ['GR', 'BS', 'CS', 'SKY'] as const;
export type Wave = (typeof WAVES)[number];

/** 物理チャンネルごとに、サービス ID が一番小さいテレビサービスの ID。テレビ以外（ワンセグ・データ放送）は含めない */
export const physicalChannelIds = (channels: readonly Service[]): Set<number> => {
  const first = new Map<string, Service>();
  for (const channel of channels) {
    if (channel.type !== 1) continue;
    const key = `${channel.channelType}:${channel.channel}`;
    const current = first.get(key);
    if (!current || channel.serviceId < current.serviceId) first.set(key, channel);
  }
  return new Set([...first.values()].map((channel) => channel.id));
};

/** 本チャンネルの ID。テレビ以外（ワンセグ・データ放送）は含めない。server の mainChannelIDs と同じ */
export const mainChannelIds = (channels: readonly Service[]): Set<number> => {
  const first = physicalChannelIds(channels);
  return new Set(
    channels
      .filter((c) => c.type === 1 && (c.channelType !== 'GR' || first.has(c.id)))
      .map((c) => c.id),
  );
};

/** チャンネルのある放送波（WAVES の順） */
export const wavesOf = (channels: readonly { channelType: string }[]): Wave[] =>
  WAVES.filter((wave) => channels.some((c) => c.channelType === wave));

/** 保存されていた放送波。知らない値なら既定にする */
export const parseWave = (stored: string | null): Wave =>
  WAVES.find((wave) => wave === stored) ?? settingDefaults['kagami.guide.wave'];

/** 保存されていた「出さないチャンネル」。壊れていれば（配列でないなど）、すべて出す */
export const parseHiddenChannels = (stored: string | null): readonly number[] => {
  if (stored === null) return settingDefaults['kagami.hiddenChannels'];
  try {
    const value: unknown = JSON.parse(stored);
    return Array.isArray(value) ? value.filter((id) => Number.isSafeInteger(id) && id > 0) : [];
  } catch {
    return [];
  }
};

/** ids を出す・出さないに変えたあとの「出さないチャンネル」 */
export const withHidden = (
  hidden: readonly number[],
  ids: readonly number[],
  hide: boolean,
): number[] => {
  const rest = hidden.filter((id) => !ids.includes(id));
  return hide ? [...rest, ...ids] : rest;
};
