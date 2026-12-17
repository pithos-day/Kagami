import { Link } from 'react-router';
import { useChannels } from '../../api/epgstation/queries.ts';
import { useRelatedRecorded } from '../../api/kagami/recorded.ts';
import { t } from '../../i18n/index.ts';
import { formatDate, formatTime } from '../../lib/time.ts';
import { RecordedThumbnail } from './RecordedThumbnail.tsx';

/**
 * 録画の詳細ページの右側（狭い画面では下）に出す、関連する録画。
 * 同じルールの録画・番組名が似た録画を先に、足りない分は新しい録画で埋める（server が選ぶ）
 */
export const RelatedRecordings = ({ recordedId }: { recordedId: number }) => (
  <section>
    <h2 className="m-0 mb-2 text-base font-bold">{t('recorded.related')}</h2>
    <RelatedList recordedId={recordedId} />
  </section>
);

/** 関連する録画の一覧。読めなかったとき、読み込み中、1 本もないときは、その説明 */
const RelatedList = ({ recordedId }: { recordedId: number }) => {
  const related = useRelatedRecorded(recordedId);
  const channels = useChannels();
  const channelName = (id: number) => channels.data?.find((c) => c.id === id)?.name;

  if (related.error) return <p className="error">{related.error.message}</p>;
  if (!related.data) return <p className="muted">{t('common.loading')}</p>;
  if (related.data.length === 0) return <p className="muted">{t('recorded.related.empty')}</p>;
  return (
    <ul className="m-0 flex list-none flex-col gap-1 p-0">
      {related.data.map((item) => (
        <li key={item.id}>
          <Link
            to={`/recorded/${item.id}`}
            className="flex gap-3 rounded-lg p-2 text-inherit no-underline hover:bg-accent"
          >
            <RecordedThumbnail item={item} className="m-0 w-36 shrink-0" />
            <div className="min-w-0 flex-1">
              <p className="line-clamp-2 text-sm leading-snug font-semibold">{item.name}</p>
              <p className="mt-0.5 truncate text-xs text-muted-foreground">
                {channelName(item.channelId)}
              </p>
              <p className="truncate text-xs text-muted-foreground">
                {formatDate(item.startAt)} {formatTime(item.startAt)}
              </p>
            </div>
          </Link>
        </li>
      ))}
    </ul>
  );
};
