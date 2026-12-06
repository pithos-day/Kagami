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
});
