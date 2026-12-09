/**
 * video に重ねる層（字幕・実況コメント）に付ける属性。video と同じ親に、video と同じ大きさで置く。
 * データ放送が映像を縮めて動かすときは、この属性の付いた層も一緒に動かす（features/datacast/DataBroadcast.tsx）
 */
export const VIDEO_OVERLAY_ATTR = 'data-video-overlay';
