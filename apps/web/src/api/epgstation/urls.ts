/** img や a から直接開く EPGStation の URL。proxy 経由の同一オリジンになる */
const BASE = '/api/epg';

export const thumbnailUrl = (thumbnailId: number) => `${BASE}/thumbnails/${thumbnailId}`;

export const videoDownloadUrl = (videoFileId: number) =>
  `${BASE}/videos/${videoFileId}?isDownload=true`;
