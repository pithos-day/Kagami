import { X } from 'lucide-react';
import { useState } from 'react';
import { Link } from 'react-router';
import {
  type HistoryEntry,
  historyThumbnailUrl,
  useDeleteHistory,
  useHistory,
} from '../../api/kagami/history.ts';
import { ConfirmDialog } from '../../components/ConfirmDialog.tsx';
import { Button } from '../../components/ui/button.tsx';
import { t } from '../../i18n/index.ts';
import { formatDate, formatRange, formatTime } from '../../lib/time.ts';
import { ChannelLabel } from '../channels/ChannelLabel.tsx';

/** 視聴履歴。ライブと録画で見た番組を、最後に見た順に並べる */
export const HistoryPage = () => {
  const history = useHistory();
  const remove = useDeleteHistory();
  const [confirmClear, setConfirmClear] = useState(false);
  const entries = history.data?.entries ?? [];
  const days = history.data?.retentionDays;

  return (
    <section className="page">
      <div className="page-header flex flex-wrap items-center gap-3">
        <h1>
          {t('history.title')} {history.data && t('history.count', { count: entries.length })}
        </h1>
        {entries.length > 0 && (
          <Button
            variant="outline"
            size="sm"
            className="ml-auto"
            onClick={() => setConfirmClear(true)}
          >
            {t('history.clear')}
          </Button>
        )}
      </div>
      {days !== undefined && (
        <p className="muted mb-4 text-sm">
          {days === 0 ? t('history.retention.unlimited') : t('history.retention', { days })}
        </p>
      )}
      {history.error && <p className="error">{history.error.message}</p>}
      {remove.error && <p className="error">{remove.error.message}</p>}
      {history.isPending && <p className="muted">{t('common.loading')}</p>}
      {history.data && entries.length === 0 && <p className="muted">{t('history.empty')}</p>}
      <ul className="recorded-grid">
        {entries.map((entry) => (
          <li key={entry.id} className="relative">
            <HistoryCard entry={entry} />
            <button
              type="button"
              aria-label={t('history.delete')}
              title={t('history.delete')}
              className="absolute top-1.5 right-1.5 flex size-7 items-center justify-center rounded-full border-0 bg-black/60 p-0 text-white hover:bg-black/80"
              disabled={remove.isPending}
              onClick={() => remove.mutate(entry.id)}
            >
              <X className="size-4" />
            </button>
          </li>
        ))}
      </ul>
      {confirmClear && (
        <ConfirmDialog
          title={t('history.clear.title')}
          confirmLabel={t('history.clear')}
          danger
          onConfirm={() => {
            setConfirmClear(false);
            remove.mutate(undefined);
          }}
          onCancel={() => setConfirmClear(false)}
        >
          <p className="program-dialog-meta">{t('history.clear.description')}</p>
        </ConfirmDialog>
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
    </Link>
  );
};
