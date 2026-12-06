import { useStoredFlag } from '../../lib/useStoredFlag.ts';

/** 実況コメントを流すか。視聴の妨げにならないよう、既定は流さない（流せる番組のときだけ流せる） */
export const useCommentsSetting = () => useStoredFlag('kagami.comments', false);
