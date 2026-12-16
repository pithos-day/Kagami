/** 録画の CM の検出の状態。none は出さない（NHK・mp4 ができない）、detecting は検出を待っている */
export type RecordedCmState = 'none' | 'detecting' | 'ready' | 'failed';

/**
 * CM を検出するファイル。CM は録画を mp4 にエンコードしてから 1 回だけ検出するので、mp4 だけ。
 * server が CM を集めるときと同じく、Kagami がエンコードした mp4（encodedVideoFileId）を先に選ぶ
 */
export const cmTargetFile = <F extends { id: number; type: string }>(
  files: readonly F[] | undefined,
  encodedVideoFileId: number | undefined,
): F | undefined =>
  files?.find((f) => f.id === encodedVideoFileId && f.type === 'encoded') ??
  files?.find((f) => f.type === 'encoded');

/**
 * 録画の CM の検出の状態を決める。
 * - noCm: CM の流れないチャンネル（NHK）
 * - hasTarget: 検出する mp4 がある。ないときは awaitingFile（mp4 ができる見込みがある）なら検出を待つ
 * - detection: mp4 の CM の検出の状態（まだ聞いていなければ undefined）
 */
export const recordedCmState = ({
  noCm,
  hasTarget,
  awaitingFile,
  detection,
  isError,
}: {
  noCm: boolean;
  hasTarget: boolean;
  awaitingFile: boolean;
  detection: 'pending' | 'recording' | 'failed' | 'ready' | undefined;
  isError: boolean;
}): RecordedCmState => {
  if (noCm) return 'none';
  if (!hasTarget) return awaitingFile ? 'detecting' : 'none';
  if (isError || detection === 'failed') return 'failed';
  return detection === 'ready' ? 'ready' : 'detecting';
};
