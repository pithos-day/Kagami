/**
 * 放送の HD 映像は 1440×1080 の横長の画素（画素の縦横比 4:3）で、表示すると 16:9 になる。
 * 保存用にエンコードした mp4 もこの形のまま残すが、TV（ラズパイ）の Chromium は、読み込んだときは 1920×1080 と
 * 正しく読むのに、再生を始める（ハードウェアでデコードする）と画素の比を落として 1440×1080 になり、
 * 4:3 で描いて左右に黒帯が出る（2026-12-11 に実機で確かめた）。
 * ライブと TS の再生は変換のときに正方形の画素へ直す（setsar=1）ので起きない
 */

/** 横長の画素の HD 放送の大きさ */
const ANAMORPHIC_HD = { width: 1440, height: 1080 };

/** 縦横比が 16:9 とみなせる差 */
const RATIO_TOLERANCE = 0.05;

/**
 * 映像を 16:9 の画面いっぱいに引き伸ばして出すか。video の大きさ（videoWidth・videoHeight）から決める。
 * - 1440×1080: 画素の比が使われずに 4:3 になっている放送の HD なので、16:9 に戻す
 * - 16:9: 引き伸ばしても変わらない（画素の比を使っているのに黒帯が出る端末でも、画面に合う）
 * - それ以外（4:3 の SD など）: 本当の比なので、引き伸ばさない
 */
export const fillsWideFrame = (width: number, height: number) => {
  if (width <= 0 || height <= 0) return false;
  if (width === ANAMORPHIC_HD.width && height === ANAMORPHIC_HD.height) return true;
  return Math.abs(width / height - 16 / 9) < RATIO_TOLERANCE;
};
