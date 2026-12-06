import { useLocation, useNavigate } from 'react-router';
import { useRestoreTrash } from '../../api/kagami/trash.ts';
import { t } from '../../i18n/index.ts';

/** 録画をゴミ箱に移したあと、録画一覧に渡す情報（location.state） */
export type TrashedState = { trashed: { id: number; name: string } };

/** 録画をゴミ箱に移したことと、すぐ元に戻すボタンを録画一覧の上に出す */
export const TrashedNotice = () => {
  const location = useLocation();
  const navigate = useNavigate();
  const restore = useRestoreTrash();
  const trashed = (location.state as Partial<TrashedState> | null)?.trashed;
  if (!trashed) return null;
  // 閉じたら state を消す（再読み込みや戻るでまた出さない）
  const dismiss = () => navigate('.', { replace: true, state: null });

  return (
    <div className="mb-4 flex flex-wrap items-center gap-3 rounded-lg bg-muted px-4 py-3">
      <p className="m-0 min-w-0 flex-1">{t('trash.moved', { name: trashed.name })}</p>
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
