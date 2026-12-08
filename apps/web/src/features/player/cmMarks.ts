import { useMemo } from 'react';
import { useLiveCmSignals, useRecordedCmSignals } from '../../api/kagami/cmSignals.ts';
import { t } from '../../i18n/index.ts';
import { CM_LOGICS, type CmLogic, detectCm, type Span, usesLogo } from '../../lib/cmDetect.ts';
import { detectLiveCm, hasLiveLogo } from '../../lib/liveCm.ts';
import { type RecordedCmState, recordedCmState } from '../../lib/recordedCm.ts';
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

/** 録画の CM の見分け方。見比べた結果、E（combinedEdges）に決めた */
const RECORDED_CM_LOGIC: CmLogic = 'combinedEdges';

/**
 * ライブの見分け方（試験的な機能）。試験的な機能を出していないときと、CM の流れないチャンネル（noCm）のときは
 * undefined（CM の区間を出さず、解析も頼まない）
 */
const useLiveCmLogic = (noCm: boolean): CmLogic | undefined => {
  const experimental = useExperimental();
  const logic = cmLogicSetting.use();
  return experimental && !noCm ? logic : undefined;
};

/**
 * 再生バーに出す CM の区間と、切り替えのボタンの横に出す状態。
 * ranges の単位は、録画はファイルの先頭からの秒数、ライブは放送時刻（Unix ミリ秒）
 */
export type CmMarks = { logic: CmLogic; ranges: Span[]; note: string };

const countNote = (ranges: readonly Span[]) =>
  ranges.length === 0 ? t('cm.note.none') : t('cm.note.count', { count: ranges.length });

/** 録画の CM の検出の状態と、再生バーに出す区間（ファイルの先頭からの秒数） */
export type RecordedCm = { state: RecordedCmState; ranges: Span[] };

/**
 * 録画の CM の区間（見分け方 E）。CM は録画を mp4 にエンコードしてから、CM を集めるときに 1 回だけ検出する
 * （録画を開いただけでは検出しない）。区間は検出した mp4 を再生しているときだけ出す。
 * duration・lateStart は再生しているファイルの長さ（秒）と、番組の途中から録れた録画か。
 * awaitingFile は mp4 がまだなく、できる見込みがあるとき
 */
export const useRecordedCm = ({
  recordedId,
  targetFileId,
  playingFileId,
  duration,
  lateStart,
  noCm,
  awaitingFile,
}: {
  recordedId: number;
  targetFileId: number | undefined;
  playingFileId: number | undefined;
  duration: number | undefined;
  lateStart: boolean;
  noCm: boolean;
  awaitingFile: boolean;
}): RecordedCm => {
  const signals = useRecordedCmSignals(recordedId, targetFileId, !noCm);
  const data = signals.data;
  return useMemo(() => {
    const state = recordedCmState({
      noCm,
      hasTarget: targetFileId !== undefined,
      awaitingFile,
      signals: data?.state,
      isError: signals.isError,
    });
    if (
      state !== 'ready' ||
      data?.state !== 'ready' ||
      playingFileId !== targetFileId ||
      duration === undefined ||
      !data.logo?.length
    )
      return { state, ranges: [] };
    return {
      state,
      ranges: detectCm(RECORDED_CM_LOGIC, data, { from: 0, to: duration }, { lateStart }),
    };
  }, [noCm, targetFileId, awaitingFile, data, signals.isError, playingFileId, duration, lateStart]);
};

/**
 * ライブの CM の区間（放送時刻のミリ秒）。巻き戻せる範囲のうち、見た区間だけを見分ける。
 * 試験的な機能を出していないときと、CM の流れないチャンネル（noCm）のときは undefined
 */
export const useLiveCm = (
  live: { channelId: number; quality: string; audio: string } | undefined,
  noCm: boolean,
): CmMarks | undefined => {
  const logic = useLiveCmLogic(noCm);
  const signals = useLiveCmSignals(live, TIMESHIFT_SPAN_MS, logic !== undefined);
  const data = signals.data;
  return useMemo(() => {
    if (logic === undefined) return undefined;
    if (signals.isError) return { logic, ranges: [], note: t('cm.note.failed') };
    if (!data) return { logic, ranges: [], note: t('cm.note.pending') };
    if (data.covered.length === 0)
      return {
        logic,
        ranges: [],
        note: data.pending ? t('cm.note.pending') : t('cm.note.notWatched'),
      };
    // 局ロゴの型は、見た区間の前後のコマから作る。5 分ほど見るまではできない
    if (usesLogo(logic) && !hasLiveLogo(data))
      return { logic, ranges: [], note: t('cm.note.liveLogoPending') };
    const ranges = detectLiveCm(logic, data);
    const note = countNote(ranges);
    // 解析の途中でも、解析できた区間の分は出す
    return { logic, ranges, note: data.pending ? `${note}・${t('cm.note.pending')}` : note };
  }, [logic, data, signals.isError]);
};
