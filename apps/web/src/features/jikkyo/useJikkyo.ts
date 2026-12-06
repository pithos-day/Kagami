import { useQuery } from '@tanstack/react-query';
import { request } from '../../api/kagami/request.ts';
import { type MessageKey, t } from '../../i18n/index.ts';
import { findJikkyoChannel, type JikkyoChannel, type WatchingProgram } from './match.ts';

/**
 * NX-Jikkyo の実況チャンネルといま放送中の番組・勢い（Kagami のサーバーが取り次ぐ）。
 * サーバーは 30 秒使い回すので、勢いもそれに合わせて取り直す
 */
export const useJikkyoChannels = (enabled = true) =>
  useQuery({
    queryKey: ['jikkyo', 'channels'],
    queryFn: () => request<JikkyoChannel[]>('/api/kagami/jikkyo/channels'),
    refetchInterval: 30 * 1000,
    enabled,
  });

export type JikkyoAvailability =
  | { available: true; channel: JikkyoChannel; label: string }
  | { available: false; reason: string };

const unavailable = (key: MessageKey): JikkyoAvailability => ({
  available: false,
  reason: t(key),
});

/**
 * 見ている番組の実況コメントを流せるか。
 * NX-Jikkyo の対応局（キー局・BS）で同じ時間に同じ番組を放送しているときだけ流せる
 */
export const useJikkyo = (watching: WatchingProgram | undefined): JikkyoAvailability => {
  const channels = useJikkyoChannels(watching !== undefined);
  if (!watching) return unavailable('comments.unavailable.noProgram');
  if (channels.isPending) return unavailable('comments.checking');
  if (channels.isError) return unavailable('comments.unavailable.error');
  const channel = findJikkyoChannel(watching, channels.data);
  if (!channel) return unavailable('comments.unavailable.notSimulcast');
  return { available: true, channel, label: t('comments.source', { name: channel.name }) };
};
