import { useMemo } from 'react';
import { Link } from 'react-router';
import { useChannels, useRecordedList } from '../../api/epgstation/queries.ts';
import { thumbnailUrl } from '../../api/epgstation/urls.ts';
import { formatRange } from '../../lib/time.ts';

/** 新しい録画から順に並べる */
export const RecentRecorded = () => {
  const recorded = useRecordedList({ keyword: '', page: 0 });
  const channels = useChannels();
  const channelNames = useMemo(
    () => new Map(channels.data?.map((channel) => [channel.id, channel.name])),
    [channels.data],
  );

  if (recorded.error) return <p className="error">{recorded.error.message}</p>;
  if (recorded.isPending) return <p className="muted">読み込み中…</p>;
  if (recorded.data.records.length === 0) return <p className="muted">録画はありません。</p>;

  return (
    <ul className="m-0 flex list-none flex-col gap-2 p-0">
      {recorded.data.records.map((item) => {
        const thumbnail = item.thumbnails?.[0];
        return (
          <li key={item.id}>
            <Link
              to={`/recorded/${item.id}`}
              className="flex gap-3 rounded-lg p-2 text-inherit no-underline hover:bg-accent"
            >
              <div className="relative aspect-video w-40 shrink-0 overflow-hidden rounded-md bg-muted sm:w-56">
                {thumbnail !== undefined && (
                  <img
                    src={thumbnailUrl(thumbnail)}
                    alt=""
                    loading="lazy"
                    className="h-full w-full object-cover"
                  />
                )}
                {item.isRecording && (
                  <span className="badge badge-danger absolute top-1 left-1">録画中</span>
                )}
              </div>
              <div className="min-w-0 flex-1">
                <p className="line-clamp-2 font-semibold leading-snug">{item.name}</p>
                <p className="text-xs text-muted-foreground">
                  {item.channelId !== undefined &&
                    (channelNames.get(item.channelId) ?? item.channelId)}
                  {'　'}
                  {formatRange(item.startAt, item.endAt)}
                </p>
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
