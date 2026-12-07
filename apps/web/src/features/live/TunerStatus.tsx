import { useChannelNames } from '../../api/epgstation/queries.ts';
import { useTunerUsage } from '../../api/kagami/tuner.ts';
import { PersonLabel } from '../../components/PersonLabel.tsx';
import { t } from '../../i18n/index.ts';
import { formatTime } from '../../lib/time.ts';

/** チューナーを今だれが使っているか。チューナーは 1 本なので、別のチャンネルは見られない理由が分かるようにする */
export const TunerStatus = () => {
  const usage = useTunerUsage();
  const channelNames = useChannelNames();
  if (!usage.data) return null;

  // 同じチャンネルの視聴者はまとめる（同じ人が複数の端末で見ていれば 1 回だけ）
  const viewersByChannel = new Map<number, Set<string>>();
  for (const v of usage.data.viewers) {
    const ids = viewersByChannel.get(v.channelId) ?? new Set<string>();
    ids.add(v.userId);
    viewersByChannel.set(v.channelId, ids);
  }
  const name = (id: number) => channelNames.get(id) ?? String(id);

  if (viewersByChannel.size === 0 && usage.data.recordings.length === 0) {
    return <p className="list-meta">{t('live.tuners.free')}</p>;
  }
  return (
    <ul className="tuner-status">
      {usage.data.recordings.map((r) => (
        <li key={`rec-${r.channelId}-${r.endAt}`}>
          <span className="badge badge-danger">{t('recorded.badge.recording')}</span>
          {t('live.tuners.recordingUntil', {
            channel: name(r.channelId),
            name: r.name,
            time: formatTime(r.endAt),
          })}
        </li>
      ))}
      {[...viewersByChannel].map(([channelId, ids]) => (
        <li key={`view-${channelId}`} className="flex flex-wrap items-center gap-x-1">
          <span className="badge badge-reserved">{t('live.tuners.viewing')}</span>
          {/* アイコンで区切りが分かるので「、」は挟まず、人と人の間を名前とアイコンの間より広く空ける */}
          <span className="inline-flex flex-wrap items-center gap-x-3">
            {[...ids].map((id) => (
              <PersonLabel key={id} userId={id} />
            ))}
          </span>{' '}
          {t('live.tuners.viewingChannel', { channel: name(channelId) })}
        </li>
      ))}
    </ul>
  );
};
