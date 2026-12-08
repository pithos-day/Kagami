import { useMemo } from 'react';
import {
  type RecordedCmSignals,
  useLiveCmSignals,
  useRecordedCmSignals,
} from '../../api/kagami/cmSignals.ts';
import { t } from '../../i18n/index.ts';
import { CM_LOGICS, type CmLogic, detectCm, type Span, usesLogo } from '../../lib/cmDetect.ts';
import { createStoredStore } from '../../lib/storedStore.ts';
import { useExperimental } from '../experimental/useExperimental.ts';
import { TIMESHIFT_SPAN_MS } from './timeline.ts';

const isLogic = (value: string | null): value is CmLogic =>
  (CM_LOGICS as readonly (string | null)[]).includes(value);

/** 選んでいる CM の見分け方。このブラウザだけに覚えておく */
export const cmLogicSetting = createStoredStore<CmLogic>(
  'kagami.player.cmLogic',
  (stored) => (isLogic(stored) ? stored : 'combined'),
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

const countNote = (ranges: readonly Span[]) =>
  ranges.length === 0 ? t('cm.note.none') : t('cm.note.count', { count: ranges.length });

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
 * 録画の CM の区間。duration はファイルの長さ（秒）。lateStart は番組の途中から録れた録画。
 * 試験的な機能を出していなければ undefined
 */
export const useRecordedCm = ({
  recordedId,
  videoFileId,
  duration,
  lateStart,
}: {
  recordedId: number;
  videoFileId: number | undefined;
  duration: number | undefined;
  lateStart: boolean;
}): CmMarks | undefined => {
  const logic = useCmLogic();
  const signals = useRecordedCmSignals(recordedId, videoFileId, logic !== undefined);
  const data = signals.data;
  return useMemo(() => {
    if (logic === undefined) return undefined;
    const note = recordedSignalsNote(data, signals.isError);
    if (note) return { logic, ranges: [], note };
    if (data?.state !== 'ready' || duration === undefined)
      return { logic, ranges: [], note: t('cm.note.pending') };
    if (usesLogo(logic) && !data.logo?.length)
      return { logic, ranges: [], note: t('cm.note.noLogo') };
    const ranges = detectCm(logic, data, { from: 0, to: duration }, { lateStart });
    return { logic, ranges, note: countNote(ranges) };
  }, [logic, data, signals.isError, duration, lateStart]);
};

/**
 * ライブの CM の区間（放送時刻のミリ秒）。巻き戻せる範囲のうち、見た区間だけを見分ける。
 * 試験的な機能を出していなければ undefined
 */
export const useLiveCm = (
  live: { channelId: number; quality: string; audio: string } | undefined,
): CmMarks | undefined => {
  const logic = useCmLogic();
  // ロゴを使う見分け方はライブでは使えないので、手がかりも聞かない
  const signals = useLiveCmSignals(
    live,
    TIMESHIFT_SPAN_MS,
    logic !== undefined && !usesLogo(logic),
  );
  const data = signals.data;
  return useMemo(() => {
    if (logic === undefined) return undefined;
    // ロゴの型は録画の全体から作るので、ライブでは見ない
    if (usesLogo(logic)) return { logic, ranges: [], note: t('cm.note.liveNoLogo') };
    if (signals.isError) return { logic, ranges: [], note: t('cm.note.failed') };
    if (!data) return { logic, ranges: [], note: t('cm.note.pending') };
    if (data.covered.length === 0)
      return {
        logic,
        ranges: [],
        note: data.pending ? t('cm.note.pending') : t('cm.note.notWatched'),
      };
    // 端まで広げるのは、解析した区間の端（見始めたときと、いま）
    const span = {
      from: Math.min(...data.covered.map(([from]) => from)) / 1000,
      to: Math.max(...data.covered.map(([, to]) => to)) / 1000,
    };
    const silences = data.silences.map(([a, b]) => [a / 1000, b / 1000] as const);
    const ranges = detectCm(logic, { silences }, span).map((r) => ({
      from: r.from * 1000,
      to: r.to * 1000,
    }));
    const note = countNote(ranges);
    // 解析の途中でも、解析できた区間の分は出す
    return { logic, ranges, note: data.pending ? `${note}・${t('cm.note.pending')}` : note };
  }, [logic, data, signals.isError]);
};
