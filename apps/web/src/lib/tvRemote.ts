import type { TvControl, TvDatacast, TvKey, TvRecorded, TvSettings } from '../api/kagami/tvs.ts';
import type { KeyGroup, RemoteState } from '../features/datacast/remote.ts';
import type { AudioTrack } from '../features/player/session.ts';
import { resumePosition } from '../features/recorded/watchProgress.ts';
import { t } from '../i18n/index.ts';

/** スマホからの TV の操作を、送る前に判定する（server も同じ条件で断る） */

type TvLike = { connected: boolean; power: boolean };

/** ついている TV（つながっていて電源がオン）。どの画面からでもリモコンへ移れるバーに出す */
export const tvsOn = <T extends TvLike>(tvs: readonly T[]) =>
  tvs.filter((tv) => tv.connected && tv.power);

/** TV を操作できない理由。操作できれば undefined */
export const remoteUnavailableReason = (tv: TvLike) =>
  tv.connected ? undefined : t('tv.remote.offline');

/** 電源のボタンを押せない理由。つながっていない TV も、オンなら消せる（server も消すことだけは受け付ける） */
export const powerUnavailableReason = (tv: TvLike) =>
  tv.power ? undefined : remoteUnavailableReason(tv);

/**
 * チャンネルを選んだときに送る操作。オフなら電源も入れる（チャンネルだけを送ると server は断る）
 */
export const channelControl = (tv: TvLike, channelId: number) =>
  tv.power ? { channelId } : { power: true, channelId };

/** 録画を流す操作。オフなら電源も入れる（録画だけを送ると server は断る） */
export const recordedControl = (
  tv: TvLike,
  recorded: { id: number; videoFileId: number; position: number },
) => (tv.power ? { recorded } : { power: true, recorded });

/** 録画のページの「テレビで再生」を押せない理由。押せれば undefined */
export const playOnTvUnavailableReason = (
  tv: TvLike,
  videoFileId: number | undefined,
): string | undefined =>
  videoFileId === undefined ? t('tv.playOn.noFile') : remoteUnavailableReason(tv);

/**
 * TV で録画を流し始める位置（秒）。いま見ている位置か、なければ前回の続き。
 * 始めのほうと終わりのほうなら最初から（録画のページの続きからの再生と同じ）
 */
export const tvStartPosition = (
  current: number | undefined,
  saved: number | undefined,
  durationSec: number | undefined,
) => resumePosition(current ?? saved, durationSec);

/** TV が変換して流す画質。TV の設定（saved）が、選べる画質（names）になければ既定の画質にする */
export const tvQuality = (
  saved: string | undefined,
  names: readonly string[],
  defaultName: string | undefined,
) => (saved !== undefined && names.includes(saved) ? saved : defaultName);

/** TV で聞く音声。選んでいなければ主音声 */
export const tvAudio = (settings: Pick<TvSettings, 'audio'>): AudioTrack =>
  settings.audio ?? 'main';

/** 画質を選んだときに送る値。既定の画質なら空にして、あとで既定を変えたときに TV も付いていくようにする */
export const qualityControl = (name: string, defaultName: string | undefined) => ({
  quality: name === defaultName ? '' : name,
});

/** TV が流している録画の、別に保存した副音声の URL。副音声がないか、流しているのがその mp4 でなければ undefined */
export const tvSubAudioUrl = ({ id, videoFileId, archive }: TvRecorded) =>
  archive?.state === 'done' && archive.subAudio && archive.encodedVideoFileId === videoFileId
    ? `/api/kagami/recorded/${id}/sub-audio`
    : undefined;

/**
 * TV が流しているもので選べる設定。ライブと TS の録画は変換して流すので、音声も画質も選べる。
 * mp4 の録画はそのまま流すので画質は選べず、音声は副音声を別に保存したときだけ選べる。
 * fileType は流している録画のファイルの種類（まだ分からなければ undefined で、選べない）
 */
export const tvStreamChoices = (
  tv: { power: boolean; connected: boolean; recorded?: TvRecorded },
  fileType: string | undefined,
): { audio: boolean; quality: boolean } => {
  if (!tv.power || !tv.connected) return { audio: false, quality: false };
  const transcoded = !tv.recorded || fileType === 'ts';
  return {
    audio:
      transcoded ||
      (fileType === 'encoded' && !!tv.recorded && tvSubAudioUrl(tv.recorded) !== undefined),
    quality: transcoded,
  };
};

/** 録画の終わりからこの秒数までで止まったら、終わりまで流したとみなす */
const RECORDED_END_MARGIN_SEC = 5;

/**
 * 録画を終わりまで流したか。TS の変換は終わりで止まるだけで ended が来ないので、終わりの近くで止まったかで決める。
 * 長さが分からなければ false
 */
export const reachedRecordedEnd = (positionSec: number, durationSec: number | undefined) =>
  durationSec !== undefined &&
  Number.isFinite(durationSec) &&
  durationSec > 0 &&
  positionSec >= durationSec - RECORDED_END_MARGIN_SEC;

/** 再生に失敗したら、この間隔（ミリ秒）で開き直す。続けて失敗するほど長く待つ */
export const retryDelay = (failures: number) =>
  Math.min(5000 * 2 ** Math.max(0, failures - 1), 60 * 1000);

/** 視聴用ページが server に知らせる、データ放送の状態。remote はデータ放送を出していなければ undefined */
export const tvDatacastReport = (
  disabledReason: string | undefined,
  remote: RemoteState | undefined,
): TvDatacast =>
  remote
    ? {
        disabledReason,
        open: true,
        loaded: remote.loaded,
        visible: remote.visible,
        usedKeys: [...remote.usedKeys],
      }
    : { disabledReason };

/** リモコンで見る、TV のデータ放送の文書の状態。出していなければ undefined */
export const tvRemoteState = (datacast: TvDatacast | undefined): RemoteState | undefined =>
  datacast?.open
    ? {
        loaded: datacast.loaded ?? false,
        visible: datacast.visible ?? false,
        usedKeys: new Set((datacast.usedKeys ?? []) as KeyGroup[]),
      }
    : undefined;

/**
 * 視聴用ページで押すデータ放送のキー。seen は最後に押した（開いたときにあった）キーの番号で、
 * それより新しく押されたときだけ返す（開く前に押されたキーは押さない）
 */
export const nextDatacastKey = (seen: number, key: TvKey | undefined) =>
  key && key.seq > seen ? key.key : undefined;

/** 押した時点で手元の表示に効かせる TV の設定（音量・消音・字幕・実況コメント） */
export type PendingSettings = Partial<
  Pick<TvSettings, 'volume' | 'muted' | 'captions' | 'comments'>
>;

const PENDING_KEYS = ['volume', 'muted', 'captions', 'comments'] as const;

/** 送る操作のうち、押した時点で手元の表示に効かせる設定 */
export const pendingSettings = (control: TvControl): PendingSettings => {
  const out: PendingSettings = {};
  for (const key of PENDING_KEYS) {
    if (control[key] !== undefined) Object.assign(out, { [key]: control[key] });
  }
  return out;
};

/**
 * TV の状態が届いたあと、まだ手元で効かせておく設定。届いた値が同じになった項目は外す。
 * 外すものがなければ同じものを返す（state に入れても描き直さない）
 */
export const settlePending = (pending: PendingSettings, settings: TvSettings): PendingSettings => {
  const settled = PENDING_KEYS.filter(
    (key) => pending[key] !== undefined && (settings[key] ?? false) === pending[key],
  );
  if (settled.length === 0) return pending;
  const next = { ...pending };
  for (const key of settled) delete next[key];
  return next;
};

/** 送るのに失敗した操作の設定を外す（届いている TV の状態に戻す）。ほかの操作で変えたものは残す */
export const dropPending = (pending: PendingSettings, failed: PendingSettings): PendingSettings => {
  const next = { ...pending };
  for (const key of PENDING_KEYS) {
    if (failed[key] !== undefined && next[key] === failed[key]) delete next[key];
  }
  return next;
};
