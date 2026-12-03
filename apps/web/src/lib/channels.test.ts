import { describe, expect, it } from 'vitest';
import { mainChannelIds } from './channels.ts';

const gr = (id: number, serviceId: number, channel: string, type = 1) => ({
  id,
  serviceId,
  channelType: 'GR',
  channel,
  type,
});

describe('mainChannelIds', () => {
  it('物理チャンネルごとにサービス ID が一番小さいテレビサービスだけを残す', () => {
    const ids = mainChannelIds([
      gr(2, 4113, '19'),
      gr(1, 4112, '19'),
      gr(3, 4496, '19', 192), // ワンセグ
      gr(4, 1032, '21'),
      gr(5, 1033, '21'),
    ]);
    expect([...ids].sort()).toEqual([1, 4]);
  });
});
