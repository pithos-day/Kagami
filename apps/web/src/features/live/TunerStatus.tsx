import { useMemo } from 'react';
import { useChannels } from '../../api/epgstation/queries.ts';
import { useTunerStatus } from '../../api/kagami/tuner.ts';
import { PersonLabel } from '../../components/PersonLabel.tsx';
import { formatTime } from '../../lib/time.ts';

/** チューナーを今だれが使っているか。チューナーは 1 本なので、別のチャンネルは見られない理由が分かるようにする */
export const TunerStatus = () => {
  const status = useTunerStatus();
  const channels = useChannels();
  const channelNames = useMemo(
    () => new Map(channels.data?.map((channel) => [channel.id, channel.name])),
    [channels.data],
  );
  if (!status.data) return null;

  // 同じチャンネルの視聴者はまとめる（同じ人が複数の端末で見ていれば 1 回だけ）
  const viewersByChannel = new Map<number, Set<string>>();
  for (const v of status.data.viewers) {
    const ids = viewersByChannel.get(v.channelId) ?? new Set<string>();
    ids.add(v.userId);
    viewersByChannel.set(v.channelId, ids);
  }
  const name = (id: number) => channelNames.get(id) ?? String(id);

  if (viewersByChannel.size === 0 && status.data.recordings.length === 0) {
    return <p className="list-meta">チューナーは空いています</p>;
  }
  return (
    <ul className="tuner-status">
      {status.data.recordings.map((r) => (
        <li key={`rec-${r.channelId}-${r.endAt}`}>
          <span className="badge badge-danger">録画中</span>
          {name(r.channelId)}「{r.name}」{formatTime(r.endAt)} まで
        </li>
      ))}
      {[...viewersByChannel].map(([channelId, ids]) => (
        <li key={`view-${channelId}`} className="flex flex-wrap items-center gap-x-1">
          <span className="badge badge-reserved">視聴中</span>
          {[...ids].map((id, i) => (
            <span key={id}>
              {i > 0 && '、'}
              <PersonLabel userId={id} />
            </span>
          ))}{' '}
          が {name(channelId)} を視聴中
        </li>
      ))}
    </ul>
  );
};
