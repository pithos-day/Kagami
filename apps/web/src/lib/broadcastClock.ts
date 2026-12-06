/**
 * 録画に重ねる放送当時の時計（テレビの右上の時計のような「H:MM」）の文字の並び。
 * 時刻が変わっても横にずれないよう、1 文字ずつ決まった枠に置く。時の 10 の位は 9 時台までは空けておく。
 * 画面（DOM）とスクリーンショット（canvas）で同じ並びを使う
 */

/** 枠の幅（文字の大きさに対する倍率） */
const DIGIT_EM = 0.62;
const COLON_EM = 0.34;

export type ClockCell = { char: string; x: number; width: number };

/** 時計の全体の幅（文字の大きさに対する倍率） */
export const CLOCK_WIDTH_EM = DIGIT_EM * 4 + COLON_EM;

/** 映像の大きさに対する、時計の文字の大きさと、上端・右端からの余白の割合 */
export const CLOCK_LAYOUT = { fontSize: 0.065, top: 0.045, right: 0.03 } as const;

/** 放送時刻 ms（Unix ミリ秒）の時計の文字を、左から枠ごとに返す。x と width は文字の大きさに対する倍率 */
export const clockCells = (ms: number): ClockCell[] => {
  const date = new Date(ms);
  const hours = date.getHours();
  const minutes = String(date.getMinutes()).padStart(2, '0');
  const chars = [
    hours >= 10 ? String(hours)[0] : '',
    String(hours % 10),
    ':',
    minutes[0],
    minutes[1],
  ];
  let x = 0;
  return chars.map((char, i) => {
    const width = i === 2 ? COLON_EM : DIGIT_EM;
    const cell = { char, x, width };
    x += width;
    return cell;
  });
};

/** 時計を canvas に描く。width・height は映像の大きさ */
export const drawClock = (
  context: CanvasRenderingContext2D,
  ms: number,
  width: number,
  height: number,
) => {
  const fontSize = height * CLOCK_LAYOUT.fontSize;
  const left = width * (1 - CLOCK_LAYOUT.right) - CLOCK_WIDTH_EM * fontSize;
  const top = height * CLOCK_LAYOUT.top;
  context.save();
  context.font = `600 ${fontSize}px ${CLOCK_FONT}`;
  context.textAlign = 'center';
  context.textBaseline = 'top';
  context.lineJoin = 'round';
  context.lineWidth = Math.max(2, fontSize * 0.12);
  context.strokeStyle = 'rgb(0 0 0 / 0.75)';
  context.fillStyle = '#fff';
  for (const cell of clockCells(ms)) {
    if (!cell.char) continue;
    const x = left + (cell.x + cell.width / 2) * fontSize;
    context.strokeText(cell.char, x, top);
    context.fillText(cell.char, x, top);
  }
  context.restore();
};

/** 時計の字体。数字の形がそろって見えるものを選ぶ */
export const CLOCK_FONT = '"Helvetica Neue", Arial, "Hiragino Sans", "Noto Sans JP", sans-serif';
