import { CLOCK_FONT, CLOCK_LAYOUT, CLOCK_WIDTH_EM, clockCells } from '../../lib/broadcastClock.ts';
import { useTick } from './useTick.ts';

/**
 * 録画に重ねる放送当時の時計。テレビの右上の時計のように「H:MM」を出す。
 * 大きさと位置はプレイヤーの大きさ（コンテナクエリ）に合わせ、文字は決まった枠に置くので時刻が変わっても横にずれない
 */
export const BroadcastClock = ({
  video,
  wallTime,
}: {
  video: HTMLVideoElement;
  wallTime: () => number;
}) => {
  useTick(video, 1000);
  const cells = clockCells(wallTime());
  return (
    <div
      aria-hidden
      className="pointer-events-none absolute leading-none font-semibold text-white"
      style={{
        top: `${CLOCK_LAYOUT.top * 100}cqh`,
        right: `${CLOCK_LAYOUT.right * 100}cqw`,
        fontSize: `${CLOCK_LAYOUT.fontSize * 100}cqh`,
        fontFamily: CLOCK_FONT,
        width: `${CLOCK_WIDTH_EM}em`,
        height: '1em',
        textShadow:
          '0 0 0.08em rgb(0 0 0 / 0.75), 0.04em 0.04em 0.06em rgb(0 0 0 / 0.75), -0.04em -0.04em 0.06em rgb(0 0 0 / 0.75)',
      }}
    >
      {cells.map((cell, i) => (
        <span
          // 枠の位置で並べる（順番は変わらない）
          // biome-ignore lint/suspicious/noArrayIndexKey: 枠は時刻によらず同じ数・同じ順
          key={i}
          className="absolute top-0 text-center"
          style={{ left: `${cell.x}em`, width: `${cell.width}em` }}
        >
          {cell.char}
        </span>
      ))}
    </div>
  );
};
