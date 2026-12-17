import { cn } from 'cn';
import { useEffect, useRef, useState } from 'react';
import { useSearchParams } from 'react-router';
import { useChannelNames } from '../../api/epgstation/queries.ts';
import {
  type CmLibraryEntry,
  type CmVerdict,
  cmThumbnailUrl,
  cmVideoUrl,
  useCmLibrary,
  useJudgeCm,
} from '../../api/kagami/cmLibrary.ts';
import { InfoTip } from '../../components/InfoTip.tsx';
import { t } from '../../i18n/index.ts';
import {
  arrangeCmLibrary,
  CM_LIBRARY_ORDERS,
  CM_VERDICT_FILTERS,
  type CmLibraryOrder,
  type CmVerdictFilter,
  countVerdicts,
  nextCmToReview,
} from '../../lib/cmLibrary.ts';
import { formatClockDuration } from '../../lib/format.ts';
import { choiceFromParams, withParam } from '../../lib/searchParam.ts';
import { formatDate, formatTime } from '../../lib/time.ts';
import { VideoFilePlayer } from '../player/VideoFilePlayer.tsx';
import { RecordedTabs } from '../recorded/RecordedTabs.tsx';
import { useCanSeeCmLibrary } from './cmLibraryAccess.ts';

/**
 * 録画から集めた CM の一覧（管理者だけ）。CM を選んで映像を見て、CM か CM でないかを判定する。
 * はじめは判定していない CM を、流れた番組の多い順に出す（判定すると効き目の大きいもの）
 */
export const CmLibraryPage = () => {
  const canSee = useCanSeeCmLibrary();
  const library = useCmLibrary(canSee);
  // 絞り込み（?verdict=）と並び順（?order=）は URL に持たせ、再読み込みや戻るで同じ一覧を開く
  const [searchParams, setSearchParams] = useSearchParams();
  const verdict = choiceFromParams(searchParams, 'verdict', CM_VERDICT_FILTERS, '');
  const order = choiceFromParams(searchParams, 'order', CM_LIBRARY_ORDERS, 'frequent');
  const setVerdict = (value: CmVerdictFilter) =>
    setSearchParams((prev) => withParam(prev, 'verdict', value, ''), { replace: true });
  const setOrder = (value: CmLibraryOrder) =>
    setSearchParams((prev) => withParam(prev, 'order', value, 'frequent'), { replace: true });
  const [selectedId, setSelectedId] = useState<string>();
  const list = library.data ?? [];
  const shown = arrangeCmLibrary(list, verdict, order);
  const counts = countVerdicts(list);
  const selected = list.find((e) => e.id === selectedId);

  if (!canSee)
    return (
      <section className="page">
        <RecordedTabs />
        <p className="muted">{t('cmLibrary.unavailable')}</p>
      </section>
    );
  return (
    <section className="page">
      <RecordedTabs />
      <div className="page-header">
        <div className="flex items-center gap-1">
          <h1>{t('cmLibrary.title', { count: library.data ? list.length : '' })}</h1>
          <InfoTip label={t('common.about')}>{t('cmLibrary.description')}</InfoTip>
        </div>
        {library.data && (
          <span className="list-meta">
            {t('cmLibrary.counts', {
              unjudged: counts[''],
              cm: counts.cm,
              notCm: counts.notCm,
            })}
          </span>
        )}
      </div>
      {selected && (
        <CmReview
          entry={selected}
          onClose={() => setSelectedId(undefined)}
          // 判定したら次の CM に移り、続けて見られるようにする
          onJudged={() => setSelectedId(nextCmToReview(shown, selected.id)?.id)}
        />
      )}
      <div className="mb-4 flex flex-wrap gap-2">
        <select
          value={verdict}
          onChange={(e) => setVerdict(e.target.value as CmVerdictFilter)}
          aria-label={t('cmLibrary.filter.verdict')}
        >
          <option value="">{t('cmLibrary.verdict.unjudged')}</option>
          <option value="cm">{t('cmLibrary.verdict.cm')}</option>
          <option value="notCm">{t('cmLibrary.verdict.notCm')}</option>
          <option value="all">{t('cmLibrary.filter.all')}</option>
        </select>
        <select
          value={order}
          onChange={(e) => setOrder(e.target.value as CmLibraryOrder)}
          aria-label={t('cmLibrary.order')}
        >
          <option value="frequent">{t('cmLibrary.order.frequent')}</option>
          <option value="recent">{t('cmLibrary.order.recent')}</option>
          <option value="longest">{t('cmLibrary.order.longest')}</option>
          <option value="shortest">{t('cmLibrary.order.shortest')}</option>
        </select>
      </div>
      {library.error && <p className="error">{library.error.message}</p>}
      {library.isPending && <p className="muted">{t('common.loading')}</p>}
      {library.data && list.length === 0 && <p className="muted">{t('cmLibrary.empty')}</p>}
      {list.length > 0 && shown.length === 0 && (
        <p className="muted">{t('cmLibrary.empty.filtered')}</p>
      )}
      <ul className="recorded-grid">
        {shown.map((entry) => (
          <li key={entry.id}>
            <CmCard
              entry={entry}
              selected={entry.id === selectedId}
              onSelect={() => setSelectedId(entry.id)}
            />
          </li>
        ))}
      </ul>
    </section>
  );
};

const formatAiredAt = (ms: number) => `${formatDate(ms)} ${formatTime(ms)}`;

const VerdictBadge = ({ verdict }: { verdict: CmVerdict }) => {
  if (verdict === 'cm') return <span className="badge">{t('cmLibrary.verdict.cm')}</span>;
  if (verdict === 'notCm') {
    return <span className="badge badge-danger">{t('cmLibrary.verdict.notCm')}</span>;
  }
  return null;
};

/** 一覧の 1 件。サムネイル・長さ・判定・流れた番組と回数 */
const CmCard = ({
  entry,
  selected,
  onSelect,
}: {
  entry: CmLibraryEntry;
  selected: boolean;
  onSelect: () => void;
}) => (
  <button
    type="button"
    onClick={onSelect}
    aria-pressed={selected}
    className={cn(
      'recorded-card block w-full cursor-pointer rounded-md border-0 bg-transparent p-0 text-left',
      selected && 'ring-2 ring-primary ring-offset-2 ring-offset-background',
    )}
  >
    <div className="thumbnail">
      {entry.hasVideo && <img src={cmThumbnailUrl(entry.id)} alt="" loading="lazy" />}
      <div className="thumbnail-badges">
        <VerdictBadge verdict={entry.verdict} />
      </div>
      <span className="absolute right-1.5 bottom-1.5 rounded bg-black/75 px-1.5 py-0.5 text-white text-xs tabular-nums">
        {formatClockDuration(entry.duration)}
      </span>
    </div>
    <p className="recorded-card-title">{entry.programs.join('・') || entry.origin.programName}</p>
    <p className="list-meta">
      {t('cmLibrary.airings', { airings: entry.airings, programs: entry.programs.length })}
    </p>
    <p className="list-meta">
      {t('cmLibrary.lastAired', { time: formatAiredAt(entry.lastAiredAt) })}
    </p>
  </button>
);

/** CM の映像を流し始める位置（秒）。映像は CM の 1 秒前から始まるので、CM に入ってから少しのところ */
const REVIEW_START = 2.5;

/**
 * 選んだ CM の映像と判定のボタン。一覧の手前のダイアログに出す（一覧のスクロール位置はそのまま）。
 * CM か CM じゃないかを決めたら onJudged（未判定に戻したときは移らない）。閉じるボタン・Esc・外側を押すと閉じる
 */
const CmReview = ({
  entry,
  onClose,
  onJudged,
}: {
  entry: CmLibraryEntry;
  onClose: () => void;
  onJudged: () => void;
}) => {
  const judge = useJudgeCm();
  const channelNames = useChannelNames();
  const dialogRef = useRef<HTMLDialogElement>(null);
  // 次の CM に移っても同じダイアログのまま中身だけ変える（開くのは最初の 1 回）
  useEffect(() => {
    dialogRef.current?.showModal();
  }, []);
  const set = (verdict: CmVerdict) =>
    judge.mutate(
      { id: entry.id, verdict },
      {
        onSuccess: () => {
          if (verdict !== '') onJudged();
        },
      },
    );
  return (
    // biome-ignore lint/a11y/useKeyWithClickEvents: キーボードでは Esc で閉じられる（dialog の既定の動き）
    <dialog
      ref={dialogRef}
      className="program-dialog cm-review"
      aria-label={t('cmLibrary.review')}
      onClose={onClose}
      onClick={(e) => {
        // 背景（dialog の外側）を押したら閉じる
        const r = e.currentTarget.getBoundingClientRect();
        const inside =
          e.clientX >= r.left &&
          e.clientX <= r.right &&
          e.clientY >= r.top &&
          e.clientY <= r.bottom;
        if (e.target === e.currentTarget && !inside) onClose();
      }}
    >
      <div className="grid gap-4 md:grid-cols-[minmax(0,2fr)_minmax(0,1fr)]">
        {entry.hasVideo ? (
          // 録画やクリップと同じプレイヤーで流す（覚えている音量で鳴らす）
          <div className="min-w-0 overflow-hidden rounded-md">
            <VideoFilePlayer
              key={entry.id}
              src={cmVideoUrl(entry.id)}
              start={REVIEW_START}
              info={{ title: entry.programs.join('・') || entry.origin.programName }}
            />
          </div>
        ) : (
          <p className="muted">{t('cmLibrary.noVideo')}</p>
        )}
        <div className="flex min-w-0 flex-col gap-2">
          <p className="m-0 font-semibold">
            {entry.programs.join('・') || entry.origin.programName}{' '}
            <VerdictBadge verdict={entry.verdict} />
          </p>
          <p className="list-meta m-0">
            {t('cmLibrary.airings', { airings: entry.airings, programs: entry.programs.length })}
          </p>
          <p className="list-meta m-0">
            {t('cmLibrary.aired', {
              first: formatAiredAt(entry.firstAiredAt),
              last: formatAiredAt(entry.lastAiredAt),
            })}
          </p>
          <p className="list-meta m-0">
            {t('cmLibrary.origin', {
              channel: channelNames.get(entry.origin.channelId) ?? entry.origin.channelId,
              program: entry.origin.programName,
            })}
          </p>
          {entry.hasVideo && entry.padding > 0 && (
            <p className="list-meta m-0">
              {t('cmLibrary.padding', { seconds: entry.padding.toFixed(0) })}
            </p>
          )}
          <div className="list-actions mt-2 flex flex-wrap gap-2">
            <button
              type="button"
              disabled={judge.isPending || entry.verdict === 'cm'}
              onClick={() => set('cm')}
            >
              {t('cmLibrary.judge.cm')}
            </button>
            <button
              type="button"
              disabled={judge.isPending || entry.verdict === 'notCm'}
              onClick={() => set('notCm')}
            >
              {t('cmLibrary.judge.notCm')}
            </button>
            {entry.verdict !== '' && (
              <button type="button" disabled={judge.isPending} onClick={() => set('')}>
                {t('cmLibrary.judge.clear')}
              </button>
            )}
            <button type="button" onClick={onClose}>
              {t('common.close')}
            </button>
          </div>
          {judge.error && <p className="error m-0">{judge.error.message}</p>}
        </div>
      </div>
    </dialog>
  );
};
