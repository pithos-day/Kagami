import { useMemo } from 'react';
import { useChannels, useRecordedByIds } from '../../api/epgstation/queries.ts';
import { useRecordedMeta } from '../../api/kagami/recorded.ts';
import { t } from '../../i18n/index.ts';
import { useCurrentUser } from '../auth/currentUser.ts';
import { RecordedCard } from './RecordedCard.tsx';

type Kind = 'mine' | 'favorites';

/** 自分が予約した録画（マイ録画）か、お気に入りにした録画の一覧 */
export const RecordedCollectionPage = ({ kind }: { kind: Kind }) => {
  const user = useCurrentUser();
  const meta = useRecordedMeta();
  const ids = useMemo(() => {
    if (!meta.data) return undefined;
    const keys =
      kind === 'mine'
        ? Object.entries(meta.data.owners)
            .filter(([, owner]) => owner === user.id)
            .map(([id]) => id)
        : meta.data.myFavorites;
    return keys.map(Number);
  }, [meta.data, kind, user.id]);
  const recorded = useRecordedByIds(ids);
  const channels = useChannels();
  const channelNames = useMemo(
    () => new Map(channels.data?.map((channel) => [channel.id, channel.name])),
    [channels.data],
  );

  return (
    <section className="page">
      <div className="page-header">
        <h1>
          {t(kind === 'mine' ? 'recorded.mine' : 'recorded.favorites')}{' '}
          {recorded.isPending ? '' : t('recorded.count', { count: recorded.records.length })}
        </h1>
      </div>
      {meta.error && <p className="error">{meta.error.message}</p>}
      {recorded.isPending && <p className="muted">読み込み中…</p>}
      {!recorded.isPending && recorded.records.length === 0 && (
        <p className="muted">
          {t(kind === 'mine' ? 'recorded.mine.empty' : 'recorded.favorites.empty')}
        </p>
      )}
      <ul className="recorded-grid">
        {recorded.records.map((item) => (
          <li key={item.id}>
            <RecordedCard
              item={item}
              channelName={
                item.channelId !== undefined ? channelNames.get(item.channelId) : undefined
              }
            />
          </li>
        ))}
      </ul>
    </section>
  );
};
