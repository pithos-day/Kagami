import { useStoredFlag } from '../../lib/useStoredFlag.ts';

/** 字幕を表示するか。既定は表示しない */
export const useCaptionsSetting = () => useStoredFlag('kagami.captions', false);
