import type { ThumbnailScene } from '../../api/kagami/thumbnailScene.ts';

/**
 * サムネイルに出す、録画ファイルの場面の画像。選べていなければ（選んでいる・CM の検出を待っている・選べない）
 * undefined で、EPGStation のサムネイルを出す。
 * server がコマを採点したのと同じ再生バーの画像を使う（server が位置をそろえて返すので、丸めずにそのまま使う）
 */
export const sceneImageUrl = (data: ThumbnailScene | undefined): string | undefined => {
  if (data?.state !== 'ready' || data.scene.position === undefined) return undefined;
  return `/api/play/preview/recorded/${data.videoFileId}?position=${data.scene.position}`;
};
