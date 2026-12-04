import { useMemo, useState } from 'react';
import { useChannels } from '../../api/epgstation/queries.ts';
import { thumbnailUrl } from '../../api/epgstation/urls.ts';
import { usePurgeTrash, useRestoreTrash, useTrash } from '../../api/kagami/trash.ts';
import { formatBytes } from '../../lib/format.ts';
import { formatDate, formatRange, formatTime } from '../../lib/time.ts';
import { formatPurgeRemaining } from '../../lib/trash.ts';
import { useNow } from '../../lib/useNow.ts';
import { RecordedTabs } from './RecordedTabs.tsx';

/** ゴミ箱の録画（管理者だけ）。期限が過ぎると server が録画ファイルごと削除する */
export const TrashPage = () => {
  const trash = useTrash();
  const restore = useRestoreTrash();
  const purge = usePurgeTrash();
  const channels = useChannels();
  const now = useNow();
  // 完全に削除する前に、行の中で確かめている録画
  const [confirming, setConfirming] = useState<number>();
  const channelNames = useMemo(
    () => new Map(channels.data?.map((channel) => [channel.id, channel.name])),
    [channels.data],
  );
  const days = trash.data ? Math.round(trash.data.retentionMs / (24 * 60 * 60 * 1000)) : 7;
  const busy = restore.isPending || purge.isPending;
  const error = trash.error ?? restore.error ?? purge.error;

  return (
    <section className="page">
      <RecordedTabs />
      <div className="page-header">
        <h1>ゴミ箱 {trash.data ? `${trash.data.items.length} 件` : ''}</h1>
      </div>
      <p className="muted">
        削除した録画は {days} 日間ここに残り、そのあと録画ファイルごと削除されます。
        それまでは元に戻せます。
      </p>

      {error && <p className="error">{error.message}</p>}
      {trash.isPending && <p className="muted">読み込み中…</p>}
      {trash.data?.items.length === 0 && <p className="muted">ゴミ箱は空です。</p>}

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
                  {formatDate(item.trashedAt)} {formatTime(item.trashedAt)} に削除
                  {'　'}
                  {formatPurgeRemaining(item.purgeAt, now)}
                </p>
              </div>
            </div>
            {confirming === item.id ? (
              <div className="list-actions">
                <span className="error">録画ファイルも削除され、元に戻せません</span>
                <button
                  type="button"
                  className="danger"
                  disabled={busy}
                  onClick={() =>
                    purge.mutate(item.id, { onSettled: () => setConfirming(undefined) })
                  }
                >
                  完全に削除する
                </button>
                <button type="button" disabled={busy} onClick={() => setConfirming(undefined)}>
                  やめる
                </button>
              </div>
            ) : (
              <div className="list-actions">
                <button
                  type="button"
                  className="primary"
                  disabled={busy}
                  onClick={() => restore.mutate(item.id)}
                >
                  元に戻す
                </button>
                <button
                  type="button"
                  className="danger"
                  disabled={busy}
                  onClick={() => setConfirming(item.id)}
                >
                  完全に削除
                </button>
              </div>
            )}
          </li>
        ))}
      </ul>
    </section>
  );
};
