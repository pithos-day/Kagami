import { useState } from 'react';
import type { Folder } from '../../api/kagami/folders.ts';
import { ConfirmDialog } from '../../components/ConfirmDialog.tsx';
import { Input } from '../../components/ui/input.tsx';
import { t } from '../../i18n/index.ts';
import { folderNameError } from '../../lib/folders.ts';

type Props = {
  title: string;
  confirmLabel: string;
  /** 名前を変えるときのフォルダ。作るときは undefined */
  folder?: Folder;
  /** 名前が重ならないかを見るフォルダの一覧。まだ取れていなければ undefined（server に任せる） */
  folders: Folder[] | undefined;
  onConfirm: (name: string) => void;
  onCancel: () => void;
};

/** フォルダの名前を入れるダイアログ（作る・名前を変える） */
export const FolderNameDialog = ({
  title,
  confirmLabel,
  folder,
  folders,
  onConfirm,
  onCancel,
}: Props) => {
  const [name, setName] = useState(folder?.name ?? '');
  const error = name.trim() === '' ? undefined : folderNameError(name, folders ?? [], folder?.id);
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
