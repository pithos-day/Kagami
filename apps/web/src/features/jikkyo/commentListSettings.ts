import { createStoredFlag, createStoredStore } from '../../lib/storedStore.ts';
import { type CommentColumn, type CommentColumns, parseCommentColumns } from './commentList.ts';

/** コメントリストを開いているか。最初は閉じておき、アカウントに保存する */
const openSetting = createStoredFlag('kagami.commentList.open', false, { sync: true });

export const useCommentListOpen = () => [openSetting.use(), openSetting.set] as const;

/** コメントリストに出す列。アカウントに保存する */
const columnsSetting = createStoredStore(
  'kagami.commentList.columns',
  parseCommentColumns,
  JSON.stringify,
  { sync: true },
);

export const useCommentColumns = () => {
  const columns = columnsSetting.use();
  const toggle = (column: CommentColumn, value: boolean) =>
    columnsSetting.set({ ...columnsSetting.get(), [column]: value } satisfies CommentColumns);
  return [columns, toggle] as const;
};
