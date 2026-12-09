/** 再生位置がこれ以上先へ飛んだら、シークとみなす */
const JUMP_FORWARD_MS = 5000;
/**
 * 再生位置がこれ以上前へ戻ったら、シークとみなす。
 * ライブでは hls.js がフラグメントの位置を直すたびに、放送時刻が数十ミリ秒戻ることがある。
 * これをシークとみなすと流れているコメントを出し直してしまい、行が入れ替わって見える
 */
const JUMP_BACK_MS = 1000;

/**
 * 前の描画の放送時刻 last から、この描画の放送時刻 wall への進み方。
 * - start: 最初か、シークした（流れている途中のはずのコメントを出し直す）
 * - hold: 少し戻った（追いつくまで何も出さない。last はそのままにして、同じコメントを二度出さない）
 * - advance: 進んだ（last から wall までに投稿されたコメントを出す）
 */
export const wallStep = (last: number | undefined, wall: number): 'start' | 'hold' | 'advance' => {
  if (last === undefined || wall - last > JUMP_FORWARD_MS || last - wall > JUMP_BACK_MS) {
    return 'start';
  }
  return wall < last ? 'hold' : 'advance';
};
