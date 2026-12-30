import { describe, expect, it } from 'vitest';
import {
  mainChannelIds,
  parseHiddenChannels,
  parseWave,
  physicalChannelIds,
  wavesOf,
  withHidden,
} from './channels.ts';

const service = (id: number, serviceId: number, channel: string, type = 1, channelType = 'GR') => ({
  id,
  serviceId,
  channelType,
  channel,
  type,
});

const terrestrial = [
  service(2, 4113, '19'),
  service(1, 4112, '19'),
  service(3, 4496, '19', 192), // ワンセグ
  service(4, 1032, '21'),
  service(5, 1033, '21'),
];
/** 1 つのトランスポンダに、別々の局が同居している */
const satellite = [
  service(10, 151, 'BS01_0', 1, 'BS'),
  service(11, 161, 'BS01_0', 1, 'BS'),
  service(12, 700, 'BS01_0', 192, 'BS'), // データ放送
  service(20, 296, 'CS2', 1, 'CS'),
  service(21, 298, 'CS2', 1, 'CS'),
];

describe('mainChannelIds', () => {
  it('地上波は、物理チャンネルごとにサービス ID が一番小さいテレビサービスだけを残す', () => {
    expect([...mainChannelIds(terrestrial)].sort()).toEqual([1, 4]);
  });

  it('BS/CS は、同じ物理チャンネルのテレビサービスをどれも残す', () => {
    expect([...mainChannelIds(satellite)]).toEqual([10, 11, 20, 21]);
  });
});

describe('physicalChannelIds', () => {
  it('BS/CS も、物理チャンネルごとに 1 つにする', () => {
    expect([...physicalChannelIds([...terrestrial, ...satellite])].sort((a, b) => a - b)).toEqual([
      1, 4, 10, 20,
    ]);
  });
});

describe('wavesOf', () => {
  it('チャンネルのある放送波だけを、決まった順に並べる', () => {
    expect(wavesOf([...satellite, ...terrestrial])).toEqual(['GR', 'BS', 'CS']);
    expect(wavesOf(terrestrial)).toEqual(['GR']);
    expect(wavesOf([])).toEqual([]);
  });

  it('保存された放送波が知らない値なら、地上波にする', () => {
    expect(parseWave('BS')).toBe('BS');
    expect(parseWave('XX')).toBe('GR');
    expect(parseWave(null)).toBe('GR');
  });
});

describe('出さないチャンネル', () => {
  it('保存された値を読み、壊れていればすべて出す', () => {
    expect(parseHiddenChannels('[10,20]')).toEqual([10, 20]);
    expect(parseHiddenChannels('[10,"x",-1,1.5]')).toEqual([10]);
    expect(parseHiddenChannels(null)).toEqual([]);
    expect(parseHiddenChannels('{}')).toEqual([]);
    expect(parseHiddenChannels('[1')).toEqual([]);
  });

  it('まとめて出す・出さないに変えても、同じものを重ねて持たない', () => {
    expect(withHidden([10], [10, 11], true)).toEqual([10, 11]);
    expect(withHidden([10, 11, 20], [10, 11], false)).toEqual([20]);
  });
});
