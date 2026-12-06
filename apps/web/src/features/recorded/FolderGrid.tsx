import { Folder as FolderIcon, FolderPlus } from 'lucide-react';
import { useMemo, useState } from 'react';
import { Link } from 'react-router';
import { useCreateFolder, useFolders } from '../../api/kagami/folders.ts';
import { t } from '../../i18n/index.ts';
import { folderCounts } from '../../lib/folders.ts';
import { useIsAdmin } from '../auth/currentUser.ts';
import { FolderNameDialog } from './FolderNameDialog.tsx';

/** 録画一覧の上に出すフォルダの一覧。管理者にはフォルダを作るボタンも出す */
export const FolderGrid = () => {
  const folders = useFolders();
  const isAdmin = useIsAdmin();
  const create = useCreateFolder();
  const [creating, setCreating] = useState(false);
  const counts = useMemo(() => folderCounts(folders.data?.recorded ?? {}), [folders.data]);
  const list = folders.data?.folders ?? [];
  if (list.length === 0 && !isAdmin) return null;

  return (
    <section className="folder-section" aria-label={t('folder.title')}>
      {folders.error && <p className="error">{folders.error.message}</p>}
      {create.error && <p className="error">{create.error.message}</p>}
      <ul className="folder-grid">
        {list.map((folder) => (
          <li key={folder.id}>
            <Link to={`/recorded/folders/${folder.id}`} className="folder-card">
              <FolderIcon className="size-5 shrink-0 text-muted-foreground" aria-hidden />
              <span className="folder-card-name">{folder.name}</span>
              <span className="folder-card-count">{counts.get(folder.id) ?? 0}</span>
            </Link>
          </li>
        ))}
        {isAdmin && (
          <li>
            <button
              type="button"
              className="folder-card folder-card-new"
              disabled={create.isPending}
              onClick={() => setCreating(true)}
            >
              <FolderPlus className="size-5 shrink-0" aria-hidden />
              <span className="folder-card-name">{t('folder.create')}</span>
            </button>
          </li>
        )}
      </ul>
      {creating && (
        <FolderNameDialog
          title={t('folder.create')}
          confirmLabel={t('folder.create.submit')}
          folders={folders.data?.folders}
          onConfirm={(name) => {
            create.mutate(name);
            setCreating(false);
          }}
          onCancel={() => setCreating(false)}
        />
      )}
    </section>
  );
};
