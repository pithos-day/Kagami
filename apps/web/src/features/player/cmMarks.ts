import { useMemo } from 'react';
import {
  type LiveCmSignals,
  type RecordedCmSignals,
  useLiveCmSignals,
  useRecordedCmSignals,
} from '../../api/kagami/cmSignals.ts';
import { t } from '../../i18n/index.ts';
import {
  CM_LOGICS,
  type CmComment,
  type CmLogic,
  type CmResult,
  detectCm,
  type Span,
} from '../../lib/cmDetect.ts';
import { createStoredStore } from '../../lib/storedStore.ts';
import { useNow } from '../../lib/useNow.ts';
import { useExperimental } from '../experimental/useExperimental.ts';
import type { JikkyoComment } from '../jikkyo/socket.ts';
import { TIMESHIFT_SPAN_MS } from './timeline.ts';

const isLogic = (value: string | null): value is CmLogic =>
  (CM_LOGICS as readonly (string | null)[]).includes(value);

/** 選んでいる CM の見分け方。このブラウザだけに覚えておく */
export const cmLogicSetting = createStoredStore<CmLogic>(
  'kagami.player.cmLogic',
  (stored) => (isLogic(stored) ? stored : 'silence'),
  (value) => value,
);

/** いまの見分け方。試験的な機能を出していなければ undefined（CM の区間を出さない） */
const useCmLogic = (): CmLogic | undefined => {
  const experimental = useExperimental();
  const logic = cmLogicSetting.use();
  return experimental ? logic : undefined;
};

/**
 * 再生バーに出す CM の区間と、切り替えのボタンの横に出す状態。
 * ranges の単位は、録画はファイルの先頭からの秒数、ライブは放送時刻（Unix ミリ秒）
 */
export type CmMarks = { logic: CmLogic; ranges: Span[]; note: string };

const usesSignals = (logic: CmLogic) => logic !== 'comments';
const usesComments = (logic: CmLogic) => logic === 'comments' || logic === 'combined';

/** 見分けた結果を、区間と状態の文言にする */
const marksOf = (logic: CmLogic, result: CmResult, scale: number): CmMarks => {
  if ('unavailable' in result) return { logic, ranges: [], note: t('cm.note.noComments') };
  const ranges = result.ranges.map((r) => ({ from: r.from * scale, to: r.to * scale }));
  return {
    logic,
    ranges,
    note: ranges.length === 0 ? t('cm.note.none') : t('cm.note.count', { count: ranges.length }),
  };
};

/** 手がかりがまだ使えないときの状態の文言 */
const recordedSignalsNote = (
  data: RecordedCmSignals | undefined,
  isError: boolean,
): string | undefined => {
  if (isError || data?.state === 'failed') return t('cm.note.failed');
  if (data?.state === 'recording') return t('cm.note.recording');
  if (data?.state !== 'ready') return t('cm.note.pending');
  return undefined;
};

/**
 * 録画の CM の区間。fileStart はファイルの先頭の放送時刻（ミリ秒）、duration はファイルの長さ（秒）。
 * 試験的な機能を出していなければ undefined
 */
export const useRecordedCm = ({
  recordedId,
  videoFileId,
  fileStart,
  duration,
  comments,
}: {
  recordedId: number;
  videoFileId: number | undefined;
  fileStart: number | undefined;
  duration: number | undefined;
  comments: readonly JikkyoComment[] | undefined;
}): CmMarks | undefined => {
  const logic = useCmLogic();
  const signals = useRecordedCmSignals(
    recordedId,
    videoFileId,
    logic !== undefined && usesSignals(logic),
  );
  const data = signals.data;
  return useMemo(() => {
    if (logic === undefined) return undefined;
    if (usesSignals(logic)) {
      const note = recordedSignalsNote(data, signals.isError);
      if (note) return { logic, ranges: [], note };
    }
    if (duration === undefined || (usesComments(logic) && fileStart === undefined))
      return { logic, ranges: [], note: t('cm.note.pending') };
    const cmComments: CmComment[] =
      fileStart === undefined
        ? []
        : (comments ?? []).map((c) => ({ at: (c.at - fileStart) / 1000, text: c.text }));
    const result = detectCm(logic, {
      signals: data?.state === 'ready' ? data : undefined,
      comments: cmComments,
      span: { from: 0, to: duration },
    });
    return marksOf(logic, result, 1);
  }, [logic, data, signals.isError, duration, fileStart, comments]);
};

/** ライブのコメントは受信するたびに配列に足されるので、この間隔で見分け直す */
const LIVE_REDETECT = 15 * 1000;

const toSeconds = (signals: LiveCmSignals) => ({
  silences: signals.silences.map(([a, b]) => [a / 1000, b / 1000] as const),
  cuts: signals.cuts.map((c) => c / 1000),
});

/**
 * ライブの CM の区間（放送時刻のミリ秒）。巻き戻せる範囲のうち、見た区間だけを見分ける。
 * 試験的な機能を出していなければ undefined
 */
export const useLiveCm = ({
  live,
  comments,
}: {
  live: { channelId: number; quality: string; audio: string } | undefined;
  comments: readonly JikkyoComment[] | undefined;
}): CmMarks | undefined => {
  const logic = useCmLogic();
  const signals = useLiveCmSignals(
    live,
    TIMESHIFT_SPAN_MS,
    logic !== undefined && usesSignals(logic),
  );
  const now = useNow(LIVE_REDETECT);
  const data = signals.data;
  return useMemo(() => {
    if (logic === undefined) return undefined;
    if (usesSignals(logic)) {
      if (signals.isError) return { logic, ranges: [], note: t('cm.note.failed') };
      if (!data) return { logic, ranges: [], note: t('cm.note.pending') };
      if (data.covered.length === 0 && !data.pending)
        return { logic, ranges: [], note: t('cm.note.notWatched') };
    }
    const result = detectCm(logic, {
      signals: data && toSeconds(data),
      comments: (comments ?? []).map((c) => ({ at: c.at / 1000, text: c.text })),
      span: { from: (now - TIMESHIFT_SPAN_MS) / 1000, to: now / 1000 },
    });
    const marks = marksOf(logic, result, 1000);
    // 解析の途中でも、解析できた区間の分は出す
    return usesSignals(logic) && data?.pending
      ? { ...marks, note: `${marks.note}・${t('cm.note.pending')}` }
      : marks;
  }, [logic, data, signals.isError, comments, now]);
};
