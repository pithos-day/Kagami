/**
 * 画像ファイルを中央で正方形に切り抜き、size px 四方の PNG にする。
 * <img> で読むので、iPhone の HEIC など、ブラウザが表示できる形式ならそのまま受け付けられる
 */

import { t } from '../i18n/index.ts';
export const squareImage = async (file: File, size = 256): Promise<Blob> => {
  const url = URL.createObjectURL(file);
  try {
    const img = new Image();
    img.src = url;
    await img.decode().catch(() => {
      throw new Error(t('image.loadFailed'));
    });
    const side = Math.min(img.naturalWidth, img.naturalHeight);
    const canvas = document.createElement('canvas');
    canvas.width = size;
    canvas.height = size;
    const ctx = canvas.getContext('2d');
    if (!ctx) throw new Error(t('image.convertFailed'));
    ctx.imageSmoothingQuality = 'high';
    ctx.drawImage(
      img,
      (img.naturalWidth - side) / 2,
      (img.naturalHeight - side) / 2,
      side,
      side,
      0,
      0,
      size,
      size,
    );
    return await new Promise<Blob>((resolve, reject) =>
      canvas.toBlob(
        (blob) => (blob ? resolve(blob) : reject(new Error(t('image.convertFailed')))),
        'image/png',
      ),
    );
  } finally {
    URL.revokeObjectURL(url);
  }
};
