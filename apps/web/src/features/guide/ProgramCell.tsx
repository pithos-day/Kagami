import type { Program } from '../../api/epgstation/client.ts';
import { t } from '../../i18n/index.ts';
import type { programCoverage } from '../../lib/rawCoverage.ts';
import { formatTime } from '../../lib/time.ts';
import type { ReserveMark } from './reserveState.ts';

/** 色を付けるジャンル（ARIB の大分類）。スポーツ・ドラマ・音楽・アニメだけ */
const GENRE_COLORED = new Set([1, 3, 4, 7]);

/** 番組表の 1 番組。押すと onSelect を呼ぶ */
export const ProgramCell = ({
  program,
  top,
  height,
  mark,
  rawSegments,
  past,
  highlighted,
  onSelect,
}: {
  program: Program;
  top: number;
  height: number;
  /** 予約済みなら予約の状態 */
  mark: ReserveMark | undefined;
  /** 視聴したときの映像が残っている区間（番組の長さに対する 0〜1） */
  rawSegments: ReturnType<typeof programCoverage>['segments'];
  /** 終わった番組か */
  past: boolean;
  highlighted: boolean;
  onSelect: (program: Program) => void;
}) => (
  <button
    type="button"
    className="guide-program"
    data-reserve={mark?.state}
    data-genre={GENRE_COLORED.has(program.genre1 ?? -1) ? program.genre1 : undefined}
    data-past={past || undefined}
    data-highlight={highlighted || undefined}
    style={{ top, height }}
    onClick={() => onSelect(program)}
  >
    <span className="guide-program-head">
      <span className="guide-program-time">{formatTime(program.startAt)}</span>
      <span className="guide-program-name">{program.name}</span>
    </span>
    {program.description && (
      <span className="guide-program-description">{program.description}</span>
    )}
    {rawSegments.length > 0 && (
      <span className="guide-raw" title={t('guide.raw')}>
        {rawSegments.map((segment) => (
          <span
            key={segment.from}
            style={{
              top: `${segment.from * 100}%`,
              height: `${(segment.to - segment.from) * 100}%`,
            }}
          />
        ))}
      </span>
    )}
  </button>
);
