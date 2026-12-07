import { createStoredFlag } from '../../lib/storedStore.ts';

/** 実況コメントを流すか。アカウントにも保存する */
const commentsSetting = createStoredFlag('kagami.comments', false, { sync: true });

export const useCommentsSetting = () => [commentsSetting.use(), commentsSetting.set] as const;
