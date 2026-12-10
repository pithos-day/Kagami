import { useState } from 'react';
import type { Folder } from '../../api/kagami/folders.ts';
import { ConfirmDialog } from '../../components/ConfirmDialog.tsx';
import { Input } from '../../components/ui/input.tsx';
import { t } from '../../i18n/index.ts';
import { folderNameError } from '../../lib/folders.ts';

type Props = {
  title: string;
  confirmLabel: string;
  /** 名前が重ならないかを見るフォルダの一覧。まだ取れていなければ undefined（server に任せる） */
  folders: Folder[] | undefined;
  onConfirm: (name: string) => void;
  onCancel: () => void;
};

/** 作るフォルダの名前を入れるダイアログ（名前を変えるときは、フォルダのページの鉛筆から） */
export const FolderNameDialog = ({ title, confirmLabel, folders, onConfirm, onCancel }: Props) => {
  const [name, setName] = useState('');
  const error = name.trim() === '' ? undefined : folderNameError(name, folders ?? []);
  return (
    <ConfirmDialog
      title={title}
      confirmLabel={confirmLabel}
      confirmDisabled={name.trim() === '' || error !== undefined}
      onConfirm={() => onConfirm(name.trim())}
      onCancel={onCancel}
    >
      <div className="flex flex-col gap-2">
        <Input
          aria-label={t('folder.name')}
          placeholder={t('folder.name')}
          data-autofocus
          value={name}
          aria-invalid={error ? true : undefined}
          onChange={(e) => setName(e.target.value)}
        />
        {error && <p className="error m-0 text-sm">{error}</p>}
      </div>
    </ConfirmDialog>
  );
};
