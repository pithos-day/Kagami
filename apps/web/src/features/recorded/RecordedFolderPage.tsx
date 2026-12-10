import { ChevronLeft } from 'lucide-react';
import { useState } from 'react';
import { Link, useNavigate, useParams, useSearchParams } from 'react-router';
import { RECORDED_PAGE_SIZE, useRecordedByIds } from '../../api/epgstation/queries.ts';
import { useDeleteFolder, useFolders, useRenameFolder } from '../../api/kagami/folders.ts';
import { ConfirmDialog } from '../../components/ConfirmDialog.tsx';
import { EditableTitle } from '../../components/EditableTitle.tsx';
import { t } from '../../i18n/index.ts';
import { folderNameError, folderPageIds } from '../../lib/folders.ts';
import { pageFromParams, withPage } from '../../lib/pageParam.ts';
import { useIsAdmin } from '../auth/currentUser.ts';
import { Pager } from './Pager.tsx';
import { RecordedCard } from './RecordedCard.tsx';

/** /recorded/folders/:folderId。フォルダに入っている録画を新しい順に、録画一覧と同じ件数ずつ出す */
export const RecordedFolderPage = () => {
  const folderId = useParams().folderId ?? '';
  const navigate = useNavigate();
  const folders = useFolders();
  const isAdmin = useIsAdmin();
  const rename = useRenameFolder();
  const remove = useDeleteFolder();
  // ページは URL に持たせ、詳細から戻ったときに同じページを開く
  const [searchParams, setSearchParams] = useSearchParams();
  const page = pageFromParams(searchParams);
  const [deleting, setDeleting] = useState(false);

  const folder = folders.data?.folders.find((f) => f.id === folderId);
  const { ids, total } = folderPageIds(
    folders.data?.recorded ?? {},
    folderId,
    page,
    RECORDED_PAGE_SIZE,
  );
  const recorded = useRecordedByIds(folders.data ? ids : undefined);
  const pageCount = Math.ceil(total / RECORDED_PAGE_SIZE);
  const error = folders.error ?? rename.error ?? remove.error;

  return (
    <section className="page">
      <Link to="/recorded" className="back-link">
        <ChevronLeft className="size-4" aria-hidden />
        {t('recorded.tabs.list')}
      </Link>
      {error && <p className="error">{error.message}</p>}
      {folders.isPending && <p className="muted">{t('common.loading')}</p>}
      {folders.data && !folder && <p className="muted">{t('folder.notFound')}</p>}
      {folder && (
        <>
          <div className="page-header">
            {/* 名前の変更と削除は管理者だけ（server でも断る）。名前は右の鉛筆から変える（クリップのタイトルと同じ） */}
            <EditableTitle
              value={folder.name}
              editLabel={isAdmin ? t('folder.rename') : undefined}
              inputLabel={t('folder.name')}
              submitLabel={t('folder.rename.submit')}
              problem={(name) => folderNameError(name, folders.data?.folders ?? [], folder.id)}
              pending={rename.isPending}
              error={null}
              onSubmit={(name, done) => rename.mutate({ id: folder.id, name }, { onSuccess: done })}
            >
              <h1>
                {folder.name} {t('recorded.count', { count: total })}
              </h1>
            </EditableTitle>
            {isAdmin && (
              <div className="list-actions">
                <button
                  type="button"
                  className="danger"
                  disabled={remove.isPending}
                  onClick={() => setDeleting(true)}
                >
                  {t('common.delete')}
                </button>
              </div>
            )}
          </div>
          {deleting && (
            <ConfirmDialog
              title={t('folder.delete.confirm', { name: folder.name })}
              confirmLabel={t('common.delete')}
              danger
              onConfirm={() => {
                setDeleting(false);
                remove.mutate(folder.id, {
                  onSuccess: () => navigate('/recorded', { replace: true }),
                });
              }}
              onCancel={() => setDeleting(false)}
            >
              <p className="program-dialog-meta">{t('folder.delete.note')}</p>
            </ConfirmDialog>
          )}
          {total === 0 && <p className="muted">{t('folder.empty')}</p>}
          {total > 0 && recorded.isPending && <p className="muted">{t('common.loading')}</p>}
          <ul className="recorded-grid">
            {recorded.records.map((item) => (
              <li key={item.id}>
                <RecordedCard item={item} />
              </li>
            ))}
          </ul>
          <Pager
            page={page}
            pageCount={pageCount}
            onChange={(next) => setSearchParams((prev) => withPage(prev, next))}
          />
        </>
      )}
    </section>
  );
};
