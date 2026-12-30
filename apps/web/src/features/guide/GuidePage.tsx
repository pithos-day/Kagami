import { ChevronLeft, ChevronRight } from 'lucide-react';
import { useEffect, useMemo, useRef, useState } from 'react';
import { Link } from 'react-router';
import type { Program } from '../../api/epgstation/client.ts';
import { useReserveLists, useScheduleDays } from '../../api/epgstation/queries.ts';
import { useRawCoverage } from '../../api/kagami/rawts.ts';
import { ProgramDialog } from '../../components/ProgramDialog.tsx';
import { t } from '../../i18n/index.ts';
import { parseWave, wavesOf } from '../../lib/channels.ts';
import { programCoverage } from '../../lib/rawCoverage.ts';
import { createStoredStore } from '../../lib/storedStore.ts';
import {
  addDays,
  DAY_MS,
  formatDate,
  formatTime,
  GUIDE_DAY_START_HOUR,
  guideDayStart,
  HOUR_MS,
} from '../../lib/time.ts';
import { useNow } from '../../lib/useNow.ts';
import { ChannelLogo } from '../channels/ChannelLogo.tsx';
import { useChannelFilter } from '../channels/useChannelFilter.ts';
import { WAVE_LABEL } from '../channels/waveLabel.ts';
import { GuideSearch } from './GuideSearch.tsx';
import { programBlock, timeAt, timeOffset } from './layout.ts';
import { reserveMarksByProgram } from './reserveState.ts';
import { mergeSchedules } from './schedule.ts';
import { useGuideZoom } from './useGuideZoom.ts';

/** 前の日から 8 日先までの 9 日分。終わった番組は server が残しておいたものを出す */
const PAST_DAYS = 1;
const DAYS = PAST_DAYS + 8;
/** 画面の外も、この時間ぶんは先に描いておく（速くスクロールしても空白が見えないように） */
const RENDER_MARGIN_MS = 3 * HOUR_MS;
/** 表示中の前後この時間に入る日の番組表を取りに行く */
const FETCH_MARGIN_MS = 6 * HOUR_MS;
/** ジャンプしたとき、目的の時刻の上に空けておく高さ */
const JUMP_OFFSET_PX = 60;

/** 色を付けるジャンル（ARIB の大分類）。スポーツ・ドラマ・音楽・アニメだけ */
const GENRE_COLORED = new Set([1, 3, 4, 7]);

/** 番組表に出す放送波（このブラウザに覚える） */
const waveSetting = createStoredStore('kagami.guide.wave', parseWave, String);

/** 前の日からの 9 日分を一続きに縦に並べた番組表。日付ボタンはその日の始まりまでスクロールする */
export const GuidePage = () => {
  const now = useNow();
  // 表の始まりは開いた日の前の日の 4 時で固定する（日付をまたいでも位置がずれないように）
  const [rangeStart] = useState(() => addDays(guideDayStart(Date.now()), -PAST_DAYS));
  const rangeEnd = addDays(rangeStart, DAYS);
  const days = useMemo(
    () => Array.from({ length: DAYS }, (_, i) => addDays(rangeStart, i)),
    [rangeStart],
  );

  const scrollRef = useRef<HTMLDivElement>(null);
  const syncView = () => {
    const el = scrollRef.current;
    if (!el) return;
    setView({ top: el.scrollTop, height: el.clientHeight });
  };
  // 1 分あたりの高さ。番組表の上でのピンチや Ctrl+ホイールで変わる
  const pxPerMinute = useGuideZoom(scrollRef, syncView);
  // 最初は現在時刻のあたりを取りに行く（前の日の番組表を待たずに出せるように）
  const [view, setView] = useState(() => ({
    top: Math.max(0, timeOffset(Date.now(), rangeStart, pxPerMinute) - JUMP_OFFSET_PX),
    height: 800,
  }));
  const viewStart = timeAt(view.top, rangeStart, pxPerMinute);
  const viewEnd = timeAt(view.top + view.height, rangeStart, pxPerMinute);

  // 一度表示した日は取り続ける（スクロールで戻ったときに消えないように）
  const [wantedDays, setWantedDays] = useState<ReadonlySet<number>>(new Set());
  useEffect(() => {
    const needed = days.filter(
      (day) => day < viewEnd + FETCH_MARGIN_MS && day + DAY_MS > viewStart - FETCH_MARGIN_MS,
    );
    setWantedDays((prev) =>
      needed.every((day) => prev.has(day)) ? prev : new Set([...prev, ...needed]),
    );
  }, [days, viewStart, viewEnd]);
  const { data: schedules, error } = useScheduleDays(days, DAY_MS, (day) => wantedDays.has(day));

  const { showSub, setShowSub, isShown, isMain, isHidden } = useChannelFilter();
  const { channels, programsByChannel } = useMemo(() => mergeSchedules(schedules), [schedules]);
  // 検索で選んだ番組のチャンネルは、隠していてもこのページにいる間は出す
  const [revealed, setRevealed] = useState<ReadonlySet<number>>(new Set());
  const shownChannels = channels.filter((c) => isShown(c.id) || revealed.has(c.id));
  // 放送波ごとに分けて出す（BS/CS まで一度に並べると、列が多すぎて探せない）
  const waves = wavesOf(shownChannels);
  const savedWave = waveSetting.use();
  const wave = waves.includes(savedWave) ? savedWave : waves[0];
  const visibleChannels = shownChannels.filter((c) => c.channelType === wave);
  // サブチャンネルのない放送波では、切り替えても何も変わらないので出さない
  const hasSub = channels.some(
    (c) => (wave === undefined || c.channelType === wave) && !isMain(c.id) && !isHidden(c.id),
  );
  const channelNames = useMemo(
    () => new Map(channels.map((channel) => [channel.id, channel.name])),
    [channels],
  );

  // 視聴したときの映像が残っている、終わった番組に印を付ける（その映像から保存できる）
  const raw = useRawCoverage();
  const rawChannels = raw.data?.enabled ? raw.data.channels : undefined;

  const reserveLists = useReserveLists(rangeStart, rangeEnd);
  const marks = useMemo(() => reserveMarksByProgram(reserveLists.data), [reserveLists.data]);

  const [selected, setSelected] = useState<Program>();
  const [highlight, setHighlight] = useState<number>();
  const [jump, setJump] = useState<{ time: number; channelId?: number }>();

  const hasData = channels.length > 0;

  // 最初は現在時刻の少し上を出す
  useEffect(() => {
    if (hasData) setJump({ time: Date.now() });
  }, [hasData]);

  // ジャンプは描画のあとで行う（サブチャンネルや別の放送波を出した直後は、列がまだないため）
  useEffect(() => {
    const el = scrollRef.current;
    if (!jump || !el || !hasData) return;
    el.scrollTop = Math.max(0, timeOffset(jump.time, rangeStart, pxPerMinute) - JUMP_OFFSET_PX);
    if (jump.channelId !== undefined) {
      const column = el.querySelector<HTMLElement>(`[data-channel-id="${jump.channelId}"]`);
      const hours = el.querySelector<HTMLElement>('.guide-hours');
      if (column) {
        el.scrollLeft = Math.max(0, column.offsetLeft - (hours?.offsetWidth ?? 0));
      }
    }
    setView({ top: el.scrollTop, height: el.clientHeight });
    setJump(undefined);
  }, [jump, hasData, rangeStart, pxPerMinute]);

  const jumpToProgram = (program: Program) => {
    if (isHidden(program.channelId)) setRevealed((prev) => new Set(prev).add(program.channelId));
    else if (!isShown(program.channelId)) setShowSub(true);
    const type = channels.find((c) => c.id === program.channelId)?.channelType;
    if (type !== undefined) waveSetting.set(parseWave(type));
    setHighlight(program.id);
    setJump({ time: program.startAt, channelId: program.channelId });
  };

  // 強調表示は少ししたら消す
  useEffect(() => {
    if (highlight === undefined) return;
    const id = setTimeout(() => setHighlight(undefined), 4000);
    return () => clearTimeout(id);
  }, [highlight]);

  // 画面の上端が入っている日を選択中として表示する
  const currentDay = guideDayStart(viewStart + 1);
  const totalHeight = timeOffset(rangeEnd, rangeStart, pxPerMinute);
  const nowTop =
    now >= rangeStart && now < rangeEnd ? timeOffset(now, rangeStart, pxPerMinute) : null;
  const renderFrom = viewStart - RENDER_MARGIN_MS;
  const renderTo = viewEnd + RENDER_MARGIN_MS;

  return (
    <div className="guide">
      <div className="guide-toolbar">
        <DayNav
          day={currentDay}
          first={days[0]}
          last={days[days.length - 1]}
          // ジャンプは JUMP_OFFSET_PX だけ上を空けるので、そのぶん先の時刻を渡して日の始まりを上端に合わせる
          onJump={(day) => setJump({ time: timeAt(JUMP_OFFSET_PX, day, pxPerMinute) })}
        />
        {waves.length > 1 && (
          <fieldset className="guide-waves" aria-label={t('guide.wave')}>
            {waves.map((w) => (
              <button
                key={w}
                type="button"
                aria-pressed={w === wave}
                onClick={() => {
                  waveSetting.set(w);
                  // 列が入れ替わるので、左端から見せる（時刻はそのまま）
                  if (scrollRef.current) scrollRef.current.scrollLeft = 0;
                }}
              >
                {t(WAVE_LABEL[w])}
              </button>
            ))}
          </fieldset>
        )}
        {hasSub && (
          <label className="guide-sub-toggle">
            <input
              type="checkbox"
              checked={showSub}
              onChange={(e) => setShowSub(e.target.checked)}
            />
            {t('guide.subChannels')}
          </label>
        )}
        <GuideSearch
          rangeStart={rangeStart}
          rangeEnd={rangeEnd}
          channelNames={channelNames}
          onSelect={jumpToProgram}
        />
      </div>

      {error && <p className="error">{error.message}</p>}
      {!hasData && !error && <p className="muted">{t('common.loading')}</p>}

      {hasData && visibleChannels.length === 0 && (
        <p className="muted px-4">
          {t('guide.noChannels')}{' '}
          <Link to="/settings/channels">{t('guide.noChannels.settings')}</Link>
        </p>
      )}

      <div
        className="guide-scroll"
        ref={scrollRef}
        onScroll={syncView}
        hidden={!hasData || visibleChannels.length === 0}
      >
        <div
          className="guide-grid"
          style={{
            gridTemplateColumns: `3rem repeat(${visibleChannels.length}, minmax(10rem, 1fr))`,
          }}
        >
          <div className="guide-corner" />
          {visibleChannels.map((channel) => (
            <Link
              key={channel.id}
              to={`/live/${channel.id}`}
              className="guide-channel"
              title={t('guide.watchLive')}
            >
              <ChannelLogo
                channelId={channel.id}
                name={channel.name}
                hasLogo={channel.hasLogoData}
                className="h-6 rounded"
              />
              <span className="truncate">{channel.name}</span>
            </Link>
          ))}

          <div className="guide-hours" style={{ height: totalHeight }}>
            {Array.from({ length: DAYS * 24 }, (_, i) => {
              const hour = (GUIDE_DAY_START_HOUR + i) % 24;
              const at = rangeStart + i * HOUR_MS;
              return (
                <div
                  key={at}
                  className="guide-hour"
                  data-day-start={i % 24 === 0 || undefined}
                  style={{ height: 60 * pxPerMinute }}
                >
                  {i % 24 === 0 && <span className="guide-hour-date">{formatDate(at)}</span>}
                  {hour}
                </div>
              );
            })}
          </div>

          {visibleChannels.map((channel) => (
            <div
              key={channel.id}
              className="guide-column"
              data-channel-id={channel.id}
              style={{ height: totalHeight }}
            >
              {[...(programsByChannel.get(channel.id)?.values() ?? [])].map((program) => {
                if (program.endAt <= renderFrom || program.startAt >= renderTo) return null;
                const block = programBlock(program, rangeStart, rangeEnd, pxPerMinute);
                if (!block) return null;
                const mark = marks.get(program.id);
                const rawSegments =
                  rawChannels && program.endAt <= now
                    ? programCoverage(
                        rawChannels[String(program.channelId)],
                        program.startAt,
                        program.endAt,
                        0,
                      ).segments
                    : [];
                return (
                  <button
                    key={program.id}
                    type="button"
                    className="guide-program"
                    data-reserve={mark?.state}
                    data-genre={
                      GENRE_COLORED.has(program.genre1 ?? -1) ? program.genre1 : undefined
                    }
                    data-past={program.endAt <= now || undefined}
                    data-highlight={program.id === highlight || undefined}
                    style={{ top: block.top, height: block.height }}
                    onClick={() => setSelected(program)}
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
              })}
            </div>
          ))}

          {days.slice(1).map((day) => (
            <div
              key={day}
              className="guide-day-line"
              style={{
                top: `calc(var(--guide-header) + ${timeOffset(day, rangeStart, pxPerMinute)}px)`,
              }}
            />
          ))}
          {nowTop !== null && (
            <div className="guide-now" style={{ top: `calc(var(--guide-header) + ${nowTop}px)` }} />
          )}
        </div>
      </div>

      {selected && (
        <ProgramDialog
          program={selected}
          channelName={channelNames.get(selected.channelId) ?? ''}
          mark={marks.get(selected.id)}
          onClose={() => setSelected(undefined)}
        />
      )}
    </div>
  );
};

/** 日付の切り替え。◀ 今見ている日 ▶ の形で、前後の日の始まりへ飛ぶ */
const DayNav = ({
  day,
  first,
  last,
  onJump,
}: {
  day: number;
  first: number;
  last: number;
  onJump: (day: number) => void;
}) => (
  <div className="guide-days">
    <button
      type="button"
      className="guide-day-arrow"
      aria-label={t('guide.prevDay')}
      disabled={day <= first}
      onClick={() => onJump(addDays(day, -1))}
    >
      <ChevronLeft className="size-4" />
    </button>
    <button
      type="button"
      className="guide-day-current"
      title={t('guide.dayStart')}
      onClick={() => onJump(day)}
    >
      {formatDate(day)}
    </button>
    <button
      type="button"
      className="guide-day-arrow"
      aria-label={t('guide.nextDay')}
      disabled={day >= last}
      onClick={() => onJump(addDays(day, 1))}
    >
      <ChevronRight className="size-4" />
    </button>
  </div>
);
