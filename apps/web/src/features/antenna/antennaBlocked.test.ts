import { describe, expect, it } from 'vitest';
import { antennaBlockedReason } from './antennaBlocked.ts';

const channelName = (id: number) => (id === 1 ? 'HBC' : 'STV');
const idle = { viewers: [], recordings: [] };

describe('antennaBlockedReason', () => {
  it('チューナーが空いていれば測れる', () => {
    expect(
      antennaBlockedReason({
        tuners: { total: 1, free: 1, channels: [] },
        usage: idle,
        channelId: 1,
        channelName,
      }),
    ).toBeUndefined();
  });

  it('ほかのチャンネルを録画中なら、その番組を理由にする', () => {
    expect(
      antennaBlockedReason({
        tuners: { total: 1, free: 0, channels: [2] },
        usage: { viewers: [], recordings: [{ name: 'ニュース', channelId: 2, endAt: 0 }] },
        channelId: 1,
        channelName,
      }),
    ).toMatch(/STVで「ニュース」を録画中/);
  });

  it('ほかのチャンネルを視聴中の人がいれば測れない', () => {
    expect(
      antennaBlockedReason({
        tuners: { total: 1, free: 0, channels: [2] },
        usage: { viewers: [{ userId: 'a', channelId: 2 }], recordings: [] },
        channelId: 1,
        channelName,
      }),
    ).toMatch(/STVを視聴中/);
  });

  it('同じチャンネルを受信しているなら、チューナーを分け合えるので測れる', () => {
    expect(
      antennaBlockedReason({
        tuners: { total: 1, free: 0, channels: [1] },
        usage: { viewers: [], recordings: [{ name: 'ニュース', channelId: 1, endAt: 0 }] },
        channelId: 1,
        channelName,
      }),
    ).toBeUndefined();
  });

  it('録画も視聴もなく受信を続けているだけなら、transcoder が譲るので測れる', () => {
    expect(
      antennaBlockedReason({
        tuners: { total: 1, free: 0, channels: [2] },
        usage: idle,
        channelId: 1,
        channelName,
      }),
    ).toBeUndefined();
  });

  it('チューナーの状態がまだ分からなければ止めない', () => {
    expect(
      antennaBlockedReason({ tuners: undefined, usage: idle, channelId: 1, channelName }),
    ).toBeUndefined();
  });

  it('地上波のチューナーが空いていても、BS のチューナーが埋まっていれば BS は測れない', () => {
    const tuners = {
      total: 2,
      free: 1,
      channels: [2, 3],
      groups: [
        { types: ['GR'], total: 1, free: 1 },
        { types: ['BS', 'CS'], total: 1, free: 0 },
      ],
    };
    const usage = {
      viewers: [],
      recordings: [
        { name: '地上波の番組', channelId: 3, endAt: 0 },
        { name: 'BS の番組', channelId: 2, endAt: 0 },
      ],
    };
    const channelType = (id: number) => (id === 3 ? 'GR' : 'BS');
    // 理由に挙げるのは、同じチューナーを取り合う BS の録画
    expect(antennaBlockedReason({ tuners, usage, channelId: 1, channelName, channelType })).toMatch(
      /BS の番組/,
    );
    // 地上波は空いているので測れる
    expect(
      antennaBlockedReason({ tuners, usage, channelId: 4, channelName, channelType: () => 'GR' }),
    ).toBeUndefined();
  });
});
