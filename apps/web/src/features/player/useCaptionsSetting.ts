import { createStoredFlag } from '../../lib/storedStore.ts';

/** 字幕を出すか。アカウントにも保存する */
const captionsSetting = createStoredFlag('kagami.captions', false, { sync: true });

export const useCaptionsSetting = () => [captionsSetting.use(), captionsSetting.set] as const;
