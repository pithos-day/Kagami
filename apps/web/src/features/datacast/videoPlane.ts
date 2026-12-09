/** 矩形（px） */
export type Rect = { left: number; top: number; width: number; height: number };

/** BML の文書の中の映像の位置（文書の座標。web-bml の videochanged の clientRect） */
export type PlaneRect = { left: number; top: number; right: number; bottom: number };

export type Resolution = { width: number; height: number };

/** 放送の画面の縦横比 */
const ASPECT = 16 / 9;

/**
 * video 要素の枠（width × height）の中で、映像が実際に映る 16:9 の矩形。
 * object-fit: contain と同じく、枠に収まる最大の大きさで中央に置く
 */
export const pictureRect = (width: number, height: number): Rect => {
  if (width <= 0 || height <= 0) return { left: 0, top: 0, width: 0, height: 0 };
  const w = Math.min(width, height * ASPECT);
  const h = w / ASPECT;
  return { left: (width - w) / 2, top: (height - h) / 2, width: w, height: h };
};

/**
 * BML が映像を縮めて置く位置に、video 要素を動かす transform。
 * transform-origin を映像の左上（picture の left, top）にして使う。
 * 全面に出すときや、位置が分からないときは undefined
 */
export const planeTransform = (
  picture: Rect,
  resolution: Resolution,
  plane: PlaneRect | undefined,
): string | undefined => {
  if (!plane || resolution.width <= 0 || resolution.height <= 0) return undefined;
  const sx = picture.width / resolution.width;
  const sy = picture.height / resolution.height;
  const scaleX = (plane.right - plane.left) / resolution.width;
  const scaleY = (plane.bottom - plane.top) / resolution.height;
  if (scaleX >= 1 && scaleY >= 1 && plane.left <= 0 && plane.top <= 0) return undefined;
  return `translate(${plane.left * sx}px, ${plane.top * sy}px) scale(${scaleX}, ${scaleY})`;
};
