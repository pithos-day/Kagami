import { cn } from 'cn';
import { MessageSquareText, Star } from 'lucide-react';
import { Link } from 'react-router';
import { useRecordedMeta } from '../../api/kagami/recorded.ts';
import { PersonLabel } from '../../components/PersonLabel.tsx';
import { t } from '../../i18n/index.ts';
import { formatBytes } from '../../lib/format.ts';
import { formatRange } from '../../lib/time.ts';
import { ChannelLabel } from '../channels/ChannelLabel.tsx';
import { RecordedThumbnail } from './RecordedThumbnail.tsx';
import type { ThumbnailPattern } from './thumbnailPattern.ts';

type Item = Omit<Parameters<typeof RecordedThumbnail>[0]['item'], 'videoFiles'> & {
  name: string;
  startAt: number;
  endAt: number;
  channelId?: number;
  videoFiles?: { id: number; type: 'ts' | 'encoded'; size: number }[];
};

/**
 * 録画の一覧の 1 件。サムネイル・チャンネルと時刻・番組名・予約した人・お気に入りとコメントの数。
 * pattern はサムネイルの選び方（試験的な機能。録画一覧のページだけが渡す）
 */
export const RecordedCard = ({ item, pattern }: { item: Item; pattern?: ThumbnailPattern }) => {
  const meta = useRecordedMeta();
  const owner = meta.data?.owners[item.id];
  const favorites = meta.data?.favorites[item.id] ?? 0;
  const myFavorite = meta.data?.myFavorites.includes(String(item.id)) ?? false;
  const comments = meta.data?.comments[item.id] ?? 0;
  const commentsLabel = t('recorded.comments', { count: comments.toLocaleString() });
  const size = item.videoFiles?.reduce((sum, file) => sum + file.size, 0) ?? 0;
  return (
    <Link to={`/recorded/${item.id}`} className="recorded-card">
      <RecordedThumbnail item={item} pattern={pattern} />
      <div className="list-meta">
        {item.channelId !== undefined && <ChannelLabel channelId={item.channelId} />}
        <p>{formatRange(item.startAt, item.endAt)}</p>
      </div>
      <p className="recorded-card-title">{item.name}</p>
      <p className="list-meta flex flex-wrap items-center gap-x-3 gap-y-1">
        {owner !== undefined && <PersonLabel userId={owner} />}
        <span className="inline-flex items-center gap-0.5">
          <Star
            className={cn('size-3.5', myFavorite && 'fill-amber-400 text-amber-400')}
            aria-label={t('recorded.favorites')}
          />
          {favorites}
        </span>
        {comments > 0 && (
          <span
            role="img"
            className="inline-flex items-center gap-0.5 tabular-nums"
            title={commentsLabel}
            aria-label={commentsLabel}
          >
            <MessageSquareText className="size-3.5" aria-hidden />
            <span aria-hidden>{comments.toLocaleString()}</span>
          </span>
        )}
        {size > 0 && <span>{formatBytes(size)}</span>}
      </p>
    </Link>
  );
};
