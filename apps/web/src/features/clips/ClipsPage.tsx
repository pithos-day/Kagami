import { useLocation, useNavigate, useSearchParams } from 'react-router';
import { useChannelNames } from '../../api/epgstation/queries.ts';
import { usePeople } from '../../api/kagami/auth.ts';
import { useClips, useRestoreClip } from '../../api/kagami/clips.ts';
import { useStorageStatus } from '../../api/kagami/storage.ts';
import { t } from '../../i18n/index.ts';
import { formatBytes } from '../../lib/format.ts';
import { withParam } from '../../lib/searchParam.ts';
import { RecordedTabs } from '../recorded/RecordedTabs.tsx';
import { ClipCard } from './ClipCard.tsx';

/** クリップをゴミ箱に移したあと、クリップの一覧に渡す情報（location.state） */
export type TrashedClipState = { trashedClip: { id: string; title: string } };

/** クリップの一覧（全員のもの、新しい順）。チャンネルと作った人で絞り込める */
export const ClipsPage = () => {
  const clips = useClips();
  const channelNames = useChannelNames();
  const people = usePeople();
  // 絞り込み（?channel= と ?owner=）は URL に持たせ、再読み込みや戻るで同じ一覧を開く
  const [searchParams, setSearchParams] = useSearchParams();
  const list = clips.data ?? [];
  const channels = [...new Set(list.map((c) => c.channelId))];
  const owners = [...new Set(list.map((c) => c.owner))];
  // 一覧に無いチャンネルや人が URL にあるときは絞り込まない（選択欄と食い違わないように）
  const channelParam = searchParams.get('channel') ?? '';
  const ownerParam = searchParams.get('owner') ?? '';
  const channel = channels.some((id) => String(id) === channelParam) ? channelParam : '';
  const owner = owners.includes(ownerParam) ? ownerParam : '';
  const setFilter = (key: 'channel' | 'owner', value: string) =>
    setSearchParams((prev) => withParam(prev, key, value), { replace: true });
  const shown = list.filter(
    (c) =>
      (channel === '' || String(c.channelId) === channel) && (owner === '' || c.owner === owner),
  );

  return (
    <section className="page">
      <RecordedTabs />
      <ClipTrashedNotice />
      <div className="page-header">
        <h1>{t('clips.title', { count: clips.data ? shown.length : '' })}</h1>
        <ClipsUsage />
      </div>
      {list.length > 0 && (
        <div className="mb-4 flex flex-wrap gap-2">
          <select
            value={channel}
            onChange={(e) => setFilter('channel', e.target.value)}
            aria-label={t('clips.filter.channel')}
          >
            <option value="">{t('clips.filter.channel')}</option>
            {channels.map((id) => (
              <option key={id} value={id}>
                {channelNames.get(id) ?? id}
              </option>
            ))}
          </select>
          <select
            value={owner}
            onChange={(e) => setFilter('owner', e.target.value)}
            aria-label={t('clips.filter.owner')}
          >
            <option value="">{t('clips.filter.owner')}</option>
            {owners.map((id) => (
              <option key={id} value={id}>
                {people.data?.get(id)?.displayName ?? t('person.deleted')}
              </option>
            ))}
          </select>
        </div>
      )}
      {clips.error && <p className="error">{clips.error.message}</p>}
      {clips.isPending && <p className="muted">{t('common.loading')}</p>}
      {clips.data && list.length === 0 && <p className="muted">{t('clips.empty')}</p>}
      {list.length > 0 && shown.length === 0 && (
        <p className="muted">{t('clips.empty.filtered')}</p>
      )}
      <ul className="recorded-grid">
        {shown.map((clip) => (
          <li key={clip.id}>
            <ClipCard clip={clip} />
          </li>
        ))}
      </ul>
    </section>
  );
};

/** クリップの数と合計の大きさ（ゴミ箱のものも含む） */
const ClipsUsage = () => {
  const status = useStorageStatus();
  const clips = status.data?.clips;
  if (!clips) return null;
  return (
    <span className="list-meta">
      {t('clips.usage', { count: clips.count, size: formatBytes(clips.bytes) })}
    </span>
  );
};

/** クリップをゴミ箱に移したことと、すぐ元に戻すボタン */
const ClipTrashedNotice = () => {
  const location = useLocation();
  const navigate = useNavigate();
  const restore = useRestoreClip();
  const trashed = (location.state as Partial<TrashedClipState> | null)?.trashedClip;
  if (!trashed) return null;
  // 閉じたら state を消す（再読み込みや戻るでまた出さない）
  const dismiss = () => navigate('.', { replace: true, state: null });
  return (
    <div className="mb-4 flex flex-wrap items-center gap-3 rounded-lg bg-muted px-4 py-3">
      <p className="m-0 min-w-0 flex-1">{t('trash.moved', { name: trashed.title })}</p>
      {restore.error && <p className="error m-0">{restore.error.message}</p>}
      <div className="list-actions">
        <button
          type="button"
          disabled={restore.isPending}
          onClick={() => restore.mutate(trashed.id, { onSuccess: dismiss })}
        >
          {t('trash.restore')}
        </button>
        <button type="button" onClick={dismiss}>
          {t('common.close')}
        </button>
      </div>
    </div>
  );
};
