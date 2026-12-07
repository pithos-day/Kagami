import { useClips } from '../../api/kagami/clips.ts';
import { t } from '../../i18n/index.ts';
import { FavoritesTabs } from '../recorded/FavoritesTabs.tsx';
import { ClipCard } from './ClipCard.tsx';

/** お気に入りにしたクリップの一覧（新しい順） */
export const FavoriteClipsPage = () => {
  const clips = useClips();
  const favorites = clips.data?.filter((c) => c.favorite) ?? [];
  return (
    <section className="page">
      <FavoritesTabs />
      <div className="page-header">
        <h1>
          {t('recorded.favorites')}{' '}
          {clips.data ? t('recorded.count', { count: favorites.length }) : ''}
        </h1>
      </div>
      {clips.error && <p className="error">{clips.error.message}</p>}
      {clips.isPending && <p className="muted">{t('common.loading')}</p>}
      {clips.data && favorites.length === 0 && (
        <p className="muted">{t('clips.favorites.empty')}</p>
      )}
      <ul className="recorded-grid">
        {favorites.map((clip) => (
          <li key={clip.id}>
            <ClipCard clip={clip} />
          </li>
        ))}
      </ul>
    </section>
  );
};
