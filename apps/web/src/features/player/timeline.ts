/**
 * ライブのタイムシフトの時刻計算。hls.js のフラグメントは再生位置（秒）と放送時刻（PROGRAM-DATE-TIME）を持つ。
 * transcoder は切れ目と先頭にだけ時刻を付けるので、ほかは前のフラグメントの続きとして求める
 */

import { pad2 } from '../../lib/format.ts';
import { formatTime, HOUR_MS } from '../../lib/time.ts';

export type Fragment = { start: number; duration: number; programDateTime: number | null };

export type Timed = { start: number; duration: number; at: number };

/** 放送時刻が隣とこれ以上離れていたら、見ていない区間とみなす */
const GAP_MS = 1500;

export type Range = { from: number; to: number };

export const timedFragments = (fragments: readonly Fragment[]): Timed[] => {
  const timed: Timed[] = [];
  for (const f of fragments) {
    const prev = timed.at(-1);
    const at = f.programDateTime ?? (prev ? prev.at + prev.duration * 1000 : undefined);
    if (at === undefined) continue;
    timed.push({ start: f.start, duration: f.duration, at });
  }
  return timed;
};

/** 巻き戻せる区間（放送時刻）。つながっているフラグメントをまとめる */
export const availableRanges = (fragments: readonly Timed[]): Range[] => {
  const ranges: Range[] = [];
  for (const f of fragments) {
    const end = f.at + f.duration * 1000;
    const last = ranges.at(-1);
    if (last && Math.abs(f.at - last.to) <= GAP_MS) last.to = end;
    else ranges.push({ from: f.at, to: end });
  }
  return ranges;
};

/**
 * ライブで巻き戻せる区間（放送時刻）。受信した区間に、録画中なら録画の先頭からいままでを足す。
 * 録画から再生しているときは、受信した区間ではなく録画の全体にする
 */
export const liveAvailableRanges = (
  fragments: readonly Timed[],
  recording: LiveRecording | undefined,
  now: number,
): Range[] => {
  const received = isPlayingRecording(recording) ? [] : availableRanges(fragments);
  return recording ? [...received, { from: recording.from, to: now }] : received;
};

/** 放送時刻 wall の再生位置。見ていない区間なら、その次に見た区間の先頭にする */
export const mediaTimeAt = (fragments: readonly Timed[], wall: number): number | undefined => {
  for (const f of fragments) {
    const end = f.at + f.duration * 1000;
    if (wall < f.at) return f.start;
    if (wall < end) return f.start + (wall - f.at) / 1000;
  }
  const last = fragments.at(-1);
  return last ? last.start + last.duration : undefined;
};

/** 再生位置 time の放送時刻 */
export const wallTimeAt = (fragments: readonly Timed[], time: number): number | undefined => {
  let found: Timed | undefined;
  for (const f of fragments) {
    if (f.start > time) break;
    found = f;
  }
  if (!found) return fragments[0]?.at;
  return found.at + Math.min(time - found.start, found.duration) * 1000;
};

/** ライブの最新からこれ以内なら「ライブ」とみなす */
const LIVE_EDGE_MS = 15_000;

/** ライブの先頭（liveSyncPosition、なければ seekable の終わり）からこの秒数以内なら「ライブ」とみなす */
const LIVE_SYNC_SLACK_SEC = 3;

/**
 * ライブを再生しているとき、いまの再生位置が「ライブ」か。
 * 放送時刻 wall が最新から LIVE_EDGE_MS 以内か、再生位置 currentTime がライブの先頭 edge の近くならライブ。
 * 放送時刻が分からないときもライブとみなす
 */
export const isAtLiveEdge = ({
  wall,
  now,
  currentTime,
  edge,
}: {
  wall: number | undefined;
  now: number;
  currentTime: number;
  edge: number;
}) => wall === undefined || now - wall < LIVE_EDGE_MS || currentTime >= edge - LIVE_SYNC_SLACK_SEC;

/** 変換済みの範囲（seekable の終わり）からこの秒数より先は、変換済みとみなさずに変換し直す */
export const TRANSCODED_END_MARGIN_SEC = 1;

/**
 * ライブ視聴中に、録画中のファイルから再生できるようにするための情報。
 * from は録画ファイルの先頭の放送時刻。offset は録画から再生しているときの変換の開始位置（秒）で、
 * ライブを再生しているときは undefined
 */
export type LiveRecording = { from: number; offset?: number };

/** ライブではなく録画から再生しているか（offset は録画から再生しているときだけある） */
export const isPlayingRecording = <R extends LiveRecording>(
  recording: R | undefined,
): recording is R & { offset: number } => recording?.offset !== undefined;

/** 録画から再生しているとき、再生位置 time の放送時刻 */
export const chaseWallTime = (recording: { from: number; offset: number }, time: number) =>
  recording.from + (recording.offset + time) * 1000;

/**
 * ライブ視聴で放送時刻 wall へ動くときの行き先。
 * - media: いまの video の中で time 秒へ動く
 * - recording: 録画の position 秒から変換し直す
 * - live: ライブの再生に戻る
 */
export type LiveSeek =
  | { kind: 'media'; time: number }
  | { kind: 'recording'; position: number }
  | { kind: 'live' };

/**
 * ライブを再生しているときは、受信した区間ならその中で動く。受信していない区間でも録画にあれば録画から再生し、
 * なければ次に受信した区間の先頭へ動く。最後に受信したところより先は最新にする。
 * 録画から再生しているときは、最新に近ければライブに戻り、変換済みの範囲ならその中で動き、それ以外は変換し直す
 */
export const resolveLiveSeek = ({
  wall,
  now,
  fragments,
  seekableEnd,
  recording,
}: {
  wall: number;
  now: number;
  fragments: readonly Timed[];
  seekableEnd: number;
  recording?: LiveRecording;
}): LiveSeek | undefined => {
  if (isPlayingRecording(recording)) {
    if (now - wall < LIVE_EDGE_MS) return { kind: 'live' };
    const position = Math.max(0, (wall - recording.from) / 1000);
    const local = position - recording.offset;
    if (local >= 0 && local <= seekableEnd - TRANSCODED_END_MARGIN_SEC)
      return { kind: 'media', time: local };
    return { kind: 'recording', position };
  }
  const covering = fragments.find((f) => f.at <= wall && wall < f.at + f.duration * 1000);
  if (covering) {
    return {
      kind: 'media',
      time: Math.min(covering.start + (wall - covering.at) / 1000, seekableEnd),
    };
  }
  const last = fragments.at(-1);
  const received = last ? last.at + last.duration * 1000 : undefined;
  if (recording && wall >= recording.from && (received === undefined || wall < received)) {
    return { kind: 'recording', position: (wall - recording.from) / 1000 };
  }
  const time = mediaTimeAt(fragments, wall);
  return time === undefined ? undefined : { kind: 'media', time: Math.min(time, seekableEnd) };
};

/**
 * ライブ視聴で、再生位置の放送時刻 wall から seconds 秒動くときの行き先。
 * 受信していない区間へ戻るときと、録画から再生しているときだけ放送時刻で動く。
 * 受信した区間どうしの間は、つながった再生位置のまま飛び越えるので undefined を返す（録画がないときも同じ）
 */
export const resolveLiveSeekBy = ({
  wall,
  seconds,
  now,
  fragments,
  seekableEnd,
  recording,
}: {
  wall: number | undefined;
  seconds: number;
  now: number;
  fragments: readonly Timed[];
  seekableEnd: number;
  recording?: LiveRecording;
}): LiveSeek | undefined => {
  if (!recording || wall === undefined) return undefined;
  const target = resolveLiveSeek({
    wall: Math.min(wall + seconds * 1000, now),
    now,
    fragments,
    seekableEnd,
    recording,
  });
  if (!target) return undefined;
  return isPlayingRecording(recording) || target.kind === 'recording' ? target : undefined;
};

/** ライブで巻き戻せる長さ。transcoder が残す長さ（TIMESHIFT_KEEP_HOURS）に合わせる */
export const TIMESHIFT_SPAN_MS = 3 * HOUR_MS;

export type LiveProgram = { startAt: number; endAt: number; name: string };

/** 放送時刻 wall に放送していた番組 */
export const programAt = (programs: readonly LiveProgram[], wall: number) =>
  programs.find((p) => p.startAt <= wall && wall < p.endAt);

/** from〜to の間にある番組の切れ目（番組の開始時刻） */
export const programBoundaries = (programs: readonly LiveProgram[], from: number, to: number) =>
  [...new Set(programs.map((p) => p.startAt))]
    .filter((at) => from < at && at < to)
    .sort((a, b) => a - b);

/**
 * ライブの再生バーの範囲（放送時刻）。放送中の番組の開始〜終わりを基本にして、
 * 番組の開始より前に巻き戻せる区間（earliest から）があれば、TIMESHIFT_SPAN_MS 前までを限りに左へ伸ばす。
 * 番組が分からなければ、いまから TIMESHIFT_SPAN_MS 前までにする。
 * beforeProgram が false なら左へは伸ばさない
 */
export const liveBarRange = ({
  programStart,
  programEnd,
  earliest,
  now,
  beforeProgram = true,
}: {
  programStart?: number;
  programEnd?: number;
  earliest?: number;
  now: number;
  beforeProgram?: boolean;
}): Range => {
  const limit = now - TIMESHIFT_SPAN_MS;
  if (programStart === undefined || programEnd === undefined || programEnd <= programStart) {
    return { from: limit, to: now };
  }
  const from =
    beforeProgram && earliest !== undefined && earliest < programStart
      ? Math.max(earliest, limit)
      : programStart;
  return { from: Math.min(from, programStart), to: programEnd };
};

/** 区間を from より後だけにする（from より前で終わる区間は捨てる） */
export const rangesFrom = (ranges: readonly Range[], from: number): Range[] =>
  ranges.filter((r) => r.to > from).map((r) => ({ from: Math.max(r.from, from), to: r.to }));

/** 時間（時:分:秒）。番組の開始より前はマイナスにする */
export const formatProgramTime = (seconds: number) => {
  const negative = seconds < 0 && Math.floor(Math.abs(seconds)) > 0;
  const s = Math.floor(Math.abs(seconds));
  return `${negative ? '-' : ''}${Math.floor(s / 3600)}:${pad2(Math.floor((s % 3600) / 60))}:${pad2(s % 60)}`;
};

/** 長さが分かっている文字列を max 文字までにする */
const truncate = (s: string, max: number) => (s.length > max ? `${s.slice(0, max)}…` : s);

/**
 * ライブの再生バーで、放送時刻 wall に出す時間。放送中の番組の開始からの時間にし、それより前はマイナスにして、
 * そのときの番組名を添える。番組が分からなければ undefined（呼ぶ側で時刻を出す）
 */
export const liveTimeLabel = ({
  wall,
  programStart,
  programs = [],
  withName = true,
}: {
  wall: number;
  programStart?: number;
  programs?: readonly LiveProgram[];
  withName?: boolean;
}) => {
  if (programStart === undefined) return undefined;
  const time = formatProgramTime((wall - programStart) / 1000);
  if (wall >= programStart || !withName) return time;
  const name = programAt(programs, wall)?.name;
  return name ? `${time} ${truncate(name, 24)}` : time;
};

/** 放送時刻（時:分:秒） */
export const formatClock = (ms: number) => {
  const d = new Date(ms);
  return `${formatTime(ms)}:${pad2(d.getSeconds())}`;
};

/**
 * 録画の再生バーの範囲（ファイルの先頭からの秒）。番組の途中から録った・途中で止まった録画は、
 * unrecorded なら番組の全体まで伸ばして、録っていない部分も出す（ライブの見ていない区間と同じく、再生できない色にする）。
 * program は録画の中の番組の位置（PlayerControls の ProgramSpan）
 */
export const recordedBarSpan = (
  duration: number,
  program: { start: number; duration: number } | undefined,
  unrecorded: boolean,
): Range =>
  unrecorded && program
    ? {
        from: Math.min(0, program.start),
        to: Math.max(duration, program.start + program.duration),
      }
    : { from: 0, to: duration };

/** 録画ファイルの中で再生できる区間（秒）。gaps（受信の途切れを黒で埋めた区間）を除く */
export const recordedRanges = (duration: number, gaps: readonly Range[] | undefined): Range[] => {
  const ranges: Range[] = [];
  let cursor = 0;
  for (const gap of [...(gaps ?? [])].sort((a, b) => a.from - b.from)) {
    const from = Math.max(cursor, Math.min(gap.from, duration));
    if (from > cursor) ranges.push({ from: cursor, to: from });
    cursor = Math.max(cursor, Math.min(gap.to, duration));
  }
  if (cursor < duration) ranges.push({ from: cursor, to: duration });
  return ranges;
};

/** 黒で埋めた区間の中の位置なら、その区間の終わり（次の録れている部分の先頭）にする */
export const skipGap = (sec: number, gaps: readonly Range[] | undefined) =>
  gaps?.find((g) => sec >= g.from && sec < g.to)?.to ?? sec;
