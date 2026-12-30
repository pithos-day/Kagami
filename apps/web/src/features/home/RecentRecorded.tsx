import { Link } from 'react-router';
import { useRecordedList } from '../../api/epgstation/queries.ts';
import { t } from '../../i18n/index.ts';
import { formatRange } from '../../lib/time.ts';
import { ChannelLabel } from '../channels/ChannelLabel.tsx';
import { RecordedThumbnail } from '../recorded/RecordedThumbnail.tsx';

/** 新しい録画から順に並べる */
export const RecentRecorded = () => {
  const recorded = useRecordedList({ keyword: '', page: 0 });

  if (recorded.error) return <p className="error">{recorded.error.message}</p>;
  if (recorded.isPending) return <p className="muted">{t('common.loading')}</p>;
  if (recorded.data.records.length === 0) return <p className="muted">{t('recorded.empty')}</p>;

  return (
    <ul className="m-0 flex list-none flex-col gap-2 p-0">
      {recorded.data.records.map((item) => {
        return (
          <li key={item.id}>
            <Link
              to={`/recorded/${item.id}`}
              className="flex gap-3 rounded-lg p-2 text-inherit no-underline hover:bg-accent"
            >
              <RecordedThumbnail item={item} className="mb-0 w-40 shrink-0 sm:w-56" />
              <div className="min-w-0 flex-1">
                <p className="line-clamp-2 font-semibold leading-snug">{item.name}</p>
                <div className="text-xs text-muted-foreground">
                  {item.channelId !== undefined && <ChannelLabel channelId={item.channelId} />}
                  <p>{formatRange(item.startAt, item.endAt)}</p>
                </div>
                {item.description && (
                  <p className="mt-1 line-clamp-2 text-sm text-muted-foreground">
                    {item.description}
                  </p>
                )}
              </div>
            </Link>
          </li>
        );
      })}
    </ul>
  );
};
