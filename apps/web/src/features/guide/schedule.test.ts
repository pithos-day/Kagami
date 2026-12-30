import { describe, expect, it } from 'vitest';
import { mergeSchedules } from './schedule.ts';

const nhk = { id: 1, name: 'NHK', hasLogoData: true, channelType: 'GR' };
const etv = { id: 2, name: 'Eテレ', hasLogoData: false, channelType: 'GR' };

describe('mergeSchedules', () => {
  it('日をまたぐ番組は 1 つにまとめる', () => {
    const { programsByChannel } = mergeSchedules([
      [{ channel: nhk, programs: [{ id: 10 }, { id: 11 }] }],
      [{ channel: nhk, programs: [{ id: 11 }, { id: 12 }] }],
    ]);
    expect([...(programsByChannel.get(1)?.keys() ?? [])]).toEqual([10, 11, 12]);
  });

  it('まだ取れていない日は飛ばし、チャンネルは最初に出てきた順に並べる', () => {
    const { channels } = mergeSchedules([
      undefined,
      [{ channel: etv, programs: [] }],
      [
        { channel: nhk, programs: [] },
        { channel: etv, programs: [] },
      ],
    ]);
    expect(channels.map((channel) => channel.id)).toEqual([2, 1]);
  });

  it('チャンネルは ID・名前・ロゴの有無・放送波だけを持つ', () => {
    const nhkWithService = { ...nhk, serviceId: 1024 };
    const { channels } = mergeSchedules([[{ channel: nhkWithService, programs: [] }]]);
    expect(channels).toEqual([nhk]);
  });
});
