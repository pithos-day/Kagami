import { Link } from 'react-router';
import { useStorages } from '../../api/epgstation/queries.ts';
import { type StorageAction, useStorageStatus } from '../../api/kagami/storage.ts';
import { formatBytes } from '../../lib/format.ts';
import { formatDate, formatTime } from '../../lib/time.ts';
import { useIsAdmin } from '../auth/currentUser.ts';

const OVER_MESSAGE: Record<StorageAction, string> = {
  block:
    '録画の容量が上限を超えています。新しい予約はできず、始まる直前の予約は止めます（ルールの予約は除外、手動の予約は取り消し）。',
  remove: '録画の容量が上限を超えています。保護されていない録画を古い順に消します。',
  warn: '録画の容量が上限を超えています。',
};

const EVENT_LABEL = { skipped: '予約を除外', canceled: '予約を取り消し', removed: '録画を削除' };

/** 録画の合計と上限、ディスクの空き。上限は同じサーバーのほかのサービス（Immich など）の場所を残すためのもの */
export const StorageSummary = () => {
  const status = useStorageStatus();
  const storages = useStorages();
  const disk = storages.data?.items[0];
  const limit = status.data?.limit;

  return (
    <div className="storages">
      {status.data && (
        <div className="storage">
          {limit && limit.bytes > 0 && (
            <meter
              min={0}
              max={limit.bytes}
              value={Math.min(status.data.used, limit.bytes)}
              high={limit.bytes * 0.9}
            />
          )}
          <span className="list-meta">
            録画 {formatBytes(status.data.used)}
            {limit && limit.bytes > 0 ? ` / 上限 ${formatBytes(limit.bytes)}` : '（上限なし）'}
          </span>
        </div>
      )}
      {disk && (
        <span className="list-meta" title={disk.name}>
          ディスクの空き {formatBytes(disk.available)} / {formatBytes(disk.total)}
        </span>
      )}
    </div>
  );
};

/** 上限を超えたときの警告と、上限のために止めた予約・消した録画。上限はアプリの設定で変える */
export const StorageLimitPanel = () => {
  const status = useStorageStatus();
  const isAdmin = useIsAdmin();
  if (!status.data) return null;
  const { over, limit, events } = status.data;

  return (
    <div className="flex flex-col gap-2">
      {over && (
        <p className="error">
          {OVER_MESSAGE[limit.action]}
          {isAdmin && (
            <>
              {' '}
              <Link to="/settings">上限を変える</Link>
            </>
          )}
        </p>
      )}
      {events.length > 0 && (
        <details>
          <summary className="cursor-pointer text-sm text-muted-foreground">
            録画の容量の上限のために止めた記録 {events.length} 件
          </summary>
          <ul className="mt-2 mb-0 list-none p-0 text-sm">
            {events.slice(0, 10).map((e) => (
              <li key={`${e.at}:${e.name}`}>
                <span className="text-muted-foreground">
                  {formatDate(e.at)} {formatTime(e.at)}　{EVENT_LABEL[e.kind]}
                </span>
                {'　'}
                {e.name}
              </li>
            ))}
          </ul>
        </details>
      )}
    </div>
  );
};
