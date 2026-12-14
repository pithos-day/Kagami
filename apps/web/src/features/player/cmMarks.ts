import { useMemo } from 'react';
import { useLiveCmRanges, useRecordedCmSignals } from '../../api/kagami/cmSignals.ts';
import { t } from '../../i18n/index.ts';
import { type CmLogic, detectCm, type Span } from '../../lib/cmDetect.ts';
import { type RecordedCmState, recordedCmState } from '../../lib/recordedCm.ts';
import { useExperimental } from '../experimental/useExperimental.ts';
import { TIMESHIFT_SPAN_MS } from './timeline.ts';

/** 録画の CM の見分け方。見比べた結果、E（combinedEdges）に決めた */
const RECORDED_CM_LOGIC: CmLogic = 'combinedEdges';

/**
 * ライブの CM を見るとき、プレイリストの末尾から何本ぶん（2 秒のセグメントで 10 秒）遅らせて再生するか。
 * CM は流れ始めてから 3〜4 秒で見つかり、画面に届くまでさらに最大 1 秒（聞き直す間隔）かかる。hls.js の既定（3 本）では
 * プレイヤーが CM の始まりに先に着いて、CM ごとに頭の数秒を CM と扱えないので、間に合うだけ遅らせる
 */
export const LIVE_CM_SYNC_SEGMENTS = 5;

/** ライブの再生バーに出す CM の区間（放送時刻のミリ秒）と、プレイヤーの横に出す状態 */
export type LiveCmMarks = { ranges: Span[]; note: string };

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
 * ライブの CM の区間（放送時刻のミリ秒）。巻き戻せる範囲のうち、見た区間の音を集めた CM の指紋と照らし合わせて見つける。
 * 試験的な機能を出していないときと、CM の流れないチャンネル（noCm）のときは undefined（照らし合わせも頼まない）
 */
export const useLiveCm = (
  live: { channelId: number; quality: string; audio: string } | undefined,
  noCm: boolean,
): LiveCmMarks | undefined => {
  const enabled = useExperimental() && !noCm;
  const query = useLiveCmRanges(live, TIMESHIFT_SPAN_MS, enabled);
  const data = query.data;
  return useMemo(() => {
    if (!enabled) return undefined;
    if (query.isError) return { ranges: [], note: t('cm.note.failed') };
    if (!data) return { ranges: [], note: t('cm.note.pending') };
    if (data.covered.length === 0)
      return { ranges: [], note: data.pending ? t('cm.note.pending') : t('cm.note.notWatched') };
    const ranges = data.ranges.map(([from, to]) => ({ from, to }));
    const note = countNote(ranges);
    // 照らし合わせの途中でも、終えた区間の分は出す
    return { ranges, note: data.pending ? `${note}・${t('cm.note.pending')}` : note };
  }, [enabled, data, query.isError]);
};
