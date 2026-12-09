import type { ThumbnailScene } from '../../api/kagami/thumbnailScene.ts';

/**
 * サムネイルに出す、録画ファイルの場面の画像。選べていなければ（選んでいる・CM の検出を待っている・選べない）
 * undefined で、EPGStation のサムネイルを出す
 */
export const sceneImageUrl = (data: ThumbnailScene | undefined): string | undefined =>
  data?.state === 'ready' ? data.image : undefined;
