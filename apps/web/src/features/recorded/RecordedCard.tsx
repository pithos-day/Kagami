import { Star } from 'lucide-react';
import { Link } from 'react-router';
import { useRecordedMeta } from '../../api/kagami/recorded.ts';
import { PersonLabel } from '../../components/PersonLabel.tsx';
import { t } from '../../i18n/index.ts';
import { formatBytes } from '../../lib/format.ts';
import { formatRange } from '../../lib/time.ts';
import { RecordedThumbnail } from './RecordedThumbnail.tsx';

type Item = Omit<Parameters<typeof RecordedThumbnail>[0]['item'], 'videoFiles'> & {
  name: string;
  startAt: number;
  endAt: number;
  channelId?: number;
  videoFiles?: { id: number; type: 'ts' | 'encoded'; size: number }[];
};

/** 録画の一覧の 1 件。サムネイル・時刻とチャンネル・番組名・予約した人・お気に入りの数 */
export const RecordedCard = ({ item, channelName }: { item: Item; channelName?: string }) => {
  const meta = useRecordedMeta();
  const owner = meta.data?.owners[item.id];
  const favorites = meta.data?.favorites[item.id] ?? 0;
  const size = item.videoFiles?.reduce((sum, file) => sum + file.size, 0) ?? 0;
  return (
    <Link to={`/recorded/${item.id}`} className="recorded-card">
      <RecordedThumbnail item={item} />
      <p className="list-meta">
        {formatRange(item.startAt, item.endAt)}
        {'　'}
        {channelName ?? item.channelId}
      </p>
      <p className="recorded-card-title">{item.name}</p>
      <p className="list-meta flex flex-wrap items-center gap-x-3 gap-y-1">
        {owner !== undefined && <PersonLabel userId={owner} />}
        {favorites > 0 && (
          <span className="inline-flex items-center gap-0.5">
            <Star
              className="size-3.5 fill-amber-400 text-amber-400"
              aria-label={t('recorded.favorites')}
            />
            {favorites}
          </span>
        )}
        {size > 0 && <span>{formatBytes(size)}</span>}
      </p>
    </Link>
  );
};
