import { useStoredFlag } from '../../lib/useStoredFlag.ts';

/** 実況コメントを流すか。既定は流す（流せる番組のときだけ） */
export const useCommentsSetting = () => useStoredFlag('kagami.comments', true);
