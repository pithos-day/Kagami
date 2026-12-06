import { useState } from 'react';
import { useChannelNames } from '../../api/epgstation/queries.ts';
import { thumbnailUrl } from '../../api/epgstation/urls.ts';
import {
  type TrashItem,
  usePurgeTrash,
  useRestoreTrash,
  useTrash,
} from '../../api/kagami/trash.ts';
import { ConfirmDialog } from '../../components/ConfirmDialog.tsx';
import { t } from '../../i18n/index.ts';
import { formatBytes } from '../../lib/format.ts';
import { DAY_MS, formatDate, formatRange, formatTime } from '../../lib/time.ts';
import { formatPurgeRemaining } from '../../lib/trash.ts';
import { useNow } from '../../lib/useNow.ts';
import { RecordedTabs } from './RecordedTabs.tsx';

/** ゴミ箱の録画（管理者だけ）。期限が過ぎると server が録画ファイルごと削除する */
export const TrashPage = () => {
  const trash = useTrash();
  const restore = useRestoreTrash();
  const purge = usePurgeTrash();
  const now = useNow();
  // 完全に削除するかを確かめている録画
  const [purging, setPurging] = useState<TrashItem>();
  const channelNames = useChannelNames();
  const days = trash.data ? Math.round(trash.data.retentionMs / DAY_MS) : 7;
  const busy = restore.isPending || purge.isPending;
  const error = trash.error ?? restore.error ?? purge.error;

  return (
    <section className="page">
      <RecordedTabs />
      <div className="page-header">
        <h1>
          {t('trash.title')}{' '}
          {trash.data ? t('recorded.count', { count: trash.data.items.length }) : ''}
        </h1>
      </div>
      <p className="muted">{t('trash.description', { days })}</p>

      {error && <p className="error">{error.message}</p>}
      {purging && (
        <ConfirmDialog
          title={t('trash.purge.confirm', { name: purging.name })}
          confirmLabel={t('trash.purge')}
          danger
          onConfirm={() => {
            purge.mutate(purging.id);
            setPurging(undefined);
          }}
          onCancel={() => setPurging(undefined)}
        >
          <p className="program-dialog-meta">{t('trash.purge.warning')}</p>
        </ConfirmDialog>
      )}
      {trash.isPending && <p className="muted">{t('common.loading')}</p>}
      {trash.data?.items.length === 0 && <p className="muted">{t('trash.empty')}</p>}

      <ul className="list">
        {trash.data?.items.map((item) => (
          <li key={item.id} className="list-row">
            <div className="flex min-w-0 items-center gap-3">
              {item.thumbnail !== undefined && (
                <img
                  className="w-28 shrink-0 rounded"
                  src={thumbnailUrl(item.thumbnail)}
                  alt=""
                  loading="lazy"
                />
              )}
              <div className="min-w-0">
                <p className="list-title">{item.name}</p>
                <p className="list-meta">
                  {formatRange(item.startAt, item.endAt)}
                  {'　'}
                  {channelNames.get(item.channelId) ?? item.channelId}
                  {item.size > 0 && <>　{formatBytes(item.size)}</>}
                </p>
                <p className="list-meta">
                  {t('trash.trashedAt', {
                    time: `${formatDate(item.trashedAt)} ${formatTime(item.trashedAt)}`,
                  })}
                  {'　'}
                  {formatPurgeRemaining(item.purgeAt, now)}
                </p>
              </div>
            </div>
            <div className="list-actions">
              <button
                type="button"
                className="primary"
                disabled={busy}
                onClick={() => restore.mutate(item.id)}
              >
                {t('trash.restore')}
              </button>
              <button
                type="button"
                className="danger"
                disabled={busy}
                onClick={() => setPurging(item)}
              >
                {t('trash.purge')}
              </button>
            </div>
          </li>
        ))}
      </ul>
    </section>
  );
};
