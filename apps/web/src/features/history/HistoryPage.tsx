import { EllipsisVertical, Trash2, X } from 'lucide-react';
import { Link } from 'react-router';
import { type HistoryEntry, historyThumbnailUrl, useHistory } from '../../api/kagami/history.ts';
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuTrigger,
} from '../../components/ui/dropdown-menu.tsx';
import { t } from '../../i18n/index.ts';
import { formatDate, formatRange, formatTime } from '../../lib/time.ts';
import { ChannelLabel } from '../channels/ChannelLabel.tsx';
import { usePendingDeletes } from './usePendingDeletes.ts';

/** 視聴履歴。ライブと録画で見た番組を、最後に見た順に並べる */
export const HistoryPage = () => {
  const history = useHistory();
  const pending = usePendingDeletes();
  const entries = (history.data?.entries ?? []).filter((e) => !pending.hidden.has(e.id));
  const days = history.data?.retentionDays;

  return (
    <section className="page">
      <div className="page-header">
        <h1>
          {t('history.title')} {history.data && t('history.count', { count: entries.length })}
        </h1>
      </div>
      {days !== undefined && (
        <p className="muted mb-4 text-sm">
          {days === 0 ? t('history.retention.unlimited') : t('history.retention', { days })}
        </p>
      )}
      {history.error && <p className="error">{history.error.message}</p>}
      {history.isPending && <p className="muted">{t('common.loading')}</p>}
      {history.data && entries.length === 0 && <p className="muted">{t('history.empty')}</p>}
      <ul className="recorded-grid">
        {entries.map((entry) => (
          // メニューのボタンをサムネイルのすぐ下に置くため、幅から高さを出す（コンテナクエリ）
          <li key={entry.id} className="relative [container-type:inline-size]">
            <HistoryCard entry={entry} />
            <DropdownMenu modal={false}>
              <DropdownMenuTrigger
                aria-label={t('history.menu')}
                title={t('history.menu')}
                className="absolute top-[calc(56.25cqw+0.25rem)] right-0 flex size-8 items-center justify-center rounded-full border-0 bg-transparent p-0 text-muted-foreground outline-none hover:bg-muted focus-visible:ring-3 focus-visible:ring-ring/50"
              >
                <EllipsisVertical className="size-4" />
              </DropdownMenuTrigger>
              <DropdownMenuContent align="end">
                <DropdownMenuItem onSelect={() => pending.remove(entry)}>
                  <Trash2 />
                  {t('history.delete')}
                </DropdownMenuItem>
              </DropdownMenuContent>
            </DropdownMenu>
          </li>
        ))}
      </ul>
      {pending.last && (
        <div
          role="status"
          className="fixed bottom-[calc(1rem+var(--tv-remote-bar-height,0px))] left-1/2 z-50 flex w-[min(32rem,calc(100%-2rem))] -translate-x-1/2 items-center gap-3 rounded-lg bg-neutral-900 py-2 pr-2 pl-4 text-sm text-white shadow-lg"
        >
          <span className="min-w-0 flex-1 truncate">
            {t('history.deleted', { name: pending.last.name })}
          </span>
          <button
            type="button"
            className="shrink-0 rounded border-0 bg-transparent px-2 py-1 font-semibold text-sky-300 hover:bg-white/10"
            onClick={pending.undo}
          >
            {t('history.undo')}
          </button>
          <button
            type="button"
            aria-label={t('common.close')}
            className="flex size-7 shrink-0 items-center justify-center rounded-full border-0 bg-transparent p-0 text-white/70 hover:bg-white/10"
            onClick={pending.dismiss}
          >
            <X className="size-4" />
          </button>
        </div>
      )}
    </section>
  );
};

/** 履歴の 1 件。録画は録画のページへ、ライブはそのチャンネルの視聴へ進む */
const HistoryCard = ({ entry }: { entry: HistoryEntry }) => {
  const thumbnail = historyThumbnailUrl(entry);
  const to =
    entry.kind === 'recorded' ? `/recorded/${entry.recordedId}` : `/live/${entry.channelId}`;
  return (
    <Link to={to} className="recorded-card">
      <div className="thumbnail">
        {thumbnail && <img src={thumbnail} alt="" loading="lazy" />}
        <div className="thumbnail-badges">
          <span className={entry.kind === 'live' ? 'badge badge-danger' : 'badge'}>
            {t(entry.kind === 'live' ? 'history.kind.live' : 'history.kind.recorded')}
          </span>
        </div>
      </div>
      {/* 右端はメニューのボタンの場所 */}
      <div className="pr-8">
        <div className="list-meta">
          {entry.channelId > 0 && <ChannelLabel channelId={entry.channelId} />}
          <p>{formatRange(entry.startAt, entry.endAt)}</p>
        </div>
        <p className="recorded-card-title">{entry.name}</p>
        <p className="list-meta">
          {t('history.watchedAt', {
            time: `${formatDate(entry.watchedAt)} ${formatTime(entry.watchedAt)}`,
          })}
        </p>
      </div>
    </Link>
  );
};
