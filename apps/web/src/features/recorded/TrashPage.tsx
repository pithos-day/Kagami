import { useState } from 'react';
import { useChannelNames } from '../../api/epgstation/queries.ts';
import { thumbnailUrl } from '../../api/epgstation/urls.ts';
import {
  type Clip,
  clipThumbnailUrl,
  usePurgeClip,
  useRestoreClip,
} from '../../api/kagami/clips.ts';
import {
  type TrashItem,
  usePurgeTrash,
  useRestoreTrash,
  useTrash,
} from '../../api/kagami/trash.ts';
import { ConfirmDialog } from '../../components/ConfirmDialog.tsx';
import { InfoTip } from '../../components/InfoTip.tsx';
import { t } from '../../i18n/index.ts';
import { formatBytes } from '../../lib/format.ts';
import { DAY_MS, formatDate, formatRange, formatTime } from '../../lib/time.ts';
import { formatPurgeRemaining } from '../../lib/trash.ts';
import { useNow } from '../../lib/useNow.ts';
import { useIsAdmin } from '../auth/currentUser.ts';
import { RecordedTabs } from './RecordedTabs.tsx';

/**
 * ゴミ箱。録画は管理者だけ、クリップは自分が作ったもの（管理者は全部）を出す。
 * 期限が過ぎると server がファイルごと削除する
 */
export const TrashPage = () => {
  const trash = useTrash();
  const restore = useRestoreTrash();
  const purge = usePurgeTrash();
  const restoreClip = useRestoreClip();
  const purgeClip = usePurgeClip();
  const isAdmin = useIsAdmin();
  const now = useNow();
  // 完全に削除するかを確かめている録画・クリップ
  const [purging, setPurging] = useState<TrashItem>();
  const [purgingClip, setPurgingClip] = useState<Clip>();
  const channelNames = useChannelNames();
  const days = trash.data ? Math.round(trash.data.retentionMs / DAY_MS) : 7;
  const busy = restore.isPending || purge.isPending || restoreClip.isPending || purgeClip.isPending;
  const error = trash.error ?? restore.error ?? purge.error ?? restoreClip.error ?? purgeClip.error;
  const count = trash.data ? trash.data.items.length + trash.data.clips.length : undefined;

  return (
    <section className="page">
      <RecordedTabs />
      <div className="page-header">
        <div className="flex items-center gap-1">
          <h1>
            {t('trash.title')} {count === undefined ? '' : t('recorded.count', { count })}
          </h1>
          <InfoTip label={t('common.about')}>{t('trash.description', { days })}</InfoTip>
        </div>
      </div>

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
      {purgingClip && (
        <ConfirmDialog
          title={t('trash.purge.confirm', { name: purgingClip.title })}
          confirmLabel={t('trash.purge')}
          danger
          onConfirm={() => {
            purgeClip.mutate(purgingClip.id);
            setPurgingClip(undefined);
          }}
          onCancel={() => setPurgingClip(undefined)}
        >
          <p className="program-dialog-meta">{t('trash.purge.warning.clip')}</p>
        </ConfirmDialog>
      )}
      {trash.isPending && <p className="muted">{t('common.loading')}</p>}
      {count === 0 && <p className="muted">{t('trash.empty')}</p>}

      {isAdmin && trash.data && trash.data.items.length > 0 && (
        <h2 className="mt-4">{t('trash.recorded')}</h2>
      )}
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

      {trash.data && trash.data.clips.length > 0 && <h2 className="mt-4">{t('trash.clips')}</h2>}
      <ul className="list">
        {trash.data?.clips.map((clip) => (
          <li key={clip.id} className="list-row">
            <div className="flex min-w-0 items-center gap-3">
              {clip.state === 'ready' && (
                <img
                  className="w-28 shrink-0 rounded"
                  src={clipThumbnailUrl(clip.id)}
                  alt=""
                  loading="lazy"
                />
              )}
              <div className="min-w-0">
                <p className="list-title">{clip.title}</p>
                <p className="list-meta">
                  {formatRange(clip.startAt, clip.endAt)}
                  {'　'}
                  {channelNames.get(clip.channelId) ?? clip.channelId}
                  {clip.size !== undefined && clip.size > 0 && <>　{formatBytes(clip.size)}</>}
                </p>
                {clip.trashedAt !== undefined && (
                  <p className="list-meta">
                    {t('trash.trashedAt', {
                      time: `${formatDate(clip.trashedAt)} ${formatTime(clip.trashedAt)}`,
                    })}
                    {clip.purgeAt !== undefined && <>　{formatPurgeRemaining(clip.purgeAt, now)}</>}
                  </p>
                )}
              </div>
            </div>
            <div className="list-actions">
              <button
                type="button"
                className="primary"
                disabled={busy}
                onClick={() => restoreClip.mutate(clip.id)}
              >
                {t('trash.restore')}
              </button>
              <button
                type="button"
                className="danger"
                disabled={busy}
                onClick={() => setPurgingClip(clip)}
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
