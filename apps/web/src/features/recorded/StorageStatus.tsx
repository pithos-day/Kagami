import { Link } from 'react-router';
import { useStorages } from '../../api/epgstation/queries.ts';
import { type StorageAction, useStorageStatus } from '../../api/kagami/storage.ts';
import { type MessageKey, t } from '../../i18n/index.ts';
import { formatBytes } from '../../lib/format.ts';
import { STORAGE_HIGH_RATIO, storageGauge } from '../../lib/storageGauge.ts';
import { formatDate, formatTime } from '../../lib/time.ts';
import { useIsAdmin } from '../auth/currentUser.ts';

const OVER_MESSAGE = {
  block: 'storage.over.block',
  remove: 'storage.over.remove',
  warn: 'storage.over.warn',
} as const satisfies Record<StorageAction, MessageKey>;

const EVENT_LABEL = {
  skipped: 'storage.event.skipped',
  canceled: 'storage.event.canceled',
  removed: 'storage.event.removed',
} as const satisfies Record<string, MessageKey>;

/** 録画の合計と上限、ディスクの空き。上限は同じサーバーのほかのサービス（Immich など）の場所を残すためのもの */
export const StorageSummary = () => {
  const status = useStorageStatus();
  const storages = useStorages();
  const disk = storages.data?.items[0];
  const limit = status.data?.limit;
  const gauge =
    status.data && limit
      ? storageGauge({ used: status.data.used, limit: limit.bytes, available: disk?.available })
      : undefined;

  return (
    <div className="storages">
      {status.data && (
        <div className="storage">
          {gauge && (
            <span className="storage-gauge">
              <meter min={0} max={1} value={gauge.used} high={STORAGE_HIGH_RATIO} />
              {/* ディスクの空きが足りず、上限まで録画できない分。<meter> は区切りを 1 つしか描けないので重ねる */}
              {gauge.unreachable > 0 && (
                <span
                  className="storage-gauge-unreachable"
                  style={{ width: `${gauge.unreachable * 100}%` }}
                />
              )}
            </span>
          )}
          <span className="list-meta">
            {t('storage.used', { size: formatBytes(status.data.used) })}
            {limit && limit.bytes > 0
              ? t('storage.limit', { size: formatBytes(limit.bytes) })
              : t('storage.noLimit')}
          </span>
        </div>
      )}
      {disk && (
        <span className="list-meta" title={disk.name}>
          {t('storage.disk', {
            available: formatBytes(disk.available),
            total: formatBytes(disk.total),
          })}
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
          {t(OVER_MESSAGE[limit.action])}
          {isAdmin && (
            <>
              {' '}
              <Link to="/settings/storage">{t('storage.changeLimit')}</Link>
            </>
          )}
        </p>
      )}
      {events.length > 0 && (
        <details>
          <summary className="cursor-pointer text-sm text-muted-foreground">
            {t('storage.events', { count: events.length })}
          </summary>
          <ul className="mt-2 mb-0 list-none p-0 text-sm">
            {events.slice(0, 10).map((e) => (
              <li key={`${e.at}:${e.name}`}>
                <span className="text-muted-foreground">
                  {formatDate(e.at)} {formatTime(e.at)}　{t(EVENT_LABEL[e.kind])}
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
