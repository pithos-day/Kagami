/**
 * CM の区間の見分け方。transcoder が取り出した手がかり（無音）から CM の区間を決める。
 * 見分け方をいくつも並べ、切り替えて見比べるためのもの。
 * 時刻はどれも秒（録画はファイルの先頭から、ライブは放送時刻の Unix 秒）。
 *
 * 実際の録画（地デジの TS）で確かめたこと:
 * - CM の切れ目には 0.6〜1.4 秒の無音（-50dB 以下）があり、15 秒（ときどき 30 秒）おきに並ぶ
 * - CM の入りには 5 秒おきの長い無音があり、そのあとに 15 秒の倍数に並ばない番宣が 2 分ほど続くことがある
 * - 0.8 秒以上の無音は番組の本編にはほぼなく、CM の前後にだけある
 * - 録画は CM の途中から始まることがある
 * - 実況コメントの勢いでは見分けられない（勢いが落ちる理由が CM に限らない）
 * - シーンチェンジも条件にしても、TS では無音だけと同じになり、キーフレームの少ない mp4 では
 *   切れ目を取りこぼす（transcoder は手がかりとして取り出しているが、ここでは使わない）
 * - CM と番宣の間は局ロゴが消える。ただしニュースや情報番組では、本編の中でもロゴが短く消える
 *   （VTR や中継）ので、ロゴだけでは CM と見分けられないことがある
 * - 15 秒おきの無音だけだと、CM の入りの番宣（15 秒の倍数に並ばない）や、切れ目の無音が
 *   見つからない CM を取りこぼし、本編の中の無音を CM にすることがある。ロゴと合わせると両方が減る
 */

export type Span = { from: number; to: number };

export type CmSignals = {
  /** 無音の区間（[始まり, 終わり]） */
  silences: readonly (readonly [number, number])[];
  /** 1 秒ごとの、局ロゴと合う度合い（i 番目が対象の区間の先頭から i 秒）。ロゴが見つからなければ空 */
  logo?: readonly number[];
  /** 1 秒ごとの、局のウォーターマークと合う度合い（0〜1。i 番目が i 秒）。局の型がなければ空 */
  watermark?: readonly number[];
};

/**
 * 見分け方（A: 無音、B: A を広げる、C: 局ロゴ、D: C と A、E: D と録画の先頭）。
 * 録画は E を使う。ほかは E を作る段階で、見比べるためにテストに残す
 */
const CM_LOGICS = ['silence', 'extended', 'logo', 'combined', 'combinedEdges'] as const;
export type CmLogic = (typeof CM_LOGICS)[number];

/** CM の切れ目とみなす無音の長さ（秒） */
const BOUNDARY_MIN = 0.3;
const BOUNDARY_MAX = 3;
/** CM 1 本の長さ（秒）と、切れ目の間隔として許すずれ（秒）。間隔は 15 秒の 1〜4 倍 */
const CM_UNIT = 15;
const CM_TOLERANCE = 0.6;
const CM_MAX_MULTIPLE = 4;
/** 続けてこれだけの切れ目が並んだら CM とみなす（CM 2 本分） */
const MIN_BOUNDARIES = 3;
/** CM を広げる先にする長い無音（秒）。本編にはほぼない長さ */
const ANCHOR_MIN = 0.8;
/** CM の前後のこれ以内に長い無音があれば、そこまで CM を広げる（秒。番宣の 2 分ほどを越えられる長さ） */
const EXTEND_GAP = 130;
/** CM が対象の区間の端からこれ以内で始まる・終わるなら、端まで広げる（秒） */
const EDGE = 30;
/** ロゴの度合いをならす幅（秒。中央値を取る） */
const LOGO_SMOOTH = 5;
/** ロゴがないとみなす度合い（上位 25% の度合いに対する割合） */
const LOGO_ABSENT_RATIO = 0.5;
/** ロゴがない区間とみなす長さ（秒）と、つなげる隙間（秒） */
const LOGO_ABSENT_MIN = 10;
const LOGO_JOIN_GAP = 5;
/** CM とみなす、ロゴがない区間の長さ（秒） */
const LOGO_CM_MIN = 30;
/** ロゴの消えた・出た時刻から、これ以内の切れ目の無音に合わせる（秒） */
const SNAP = 8;
/** ロゴだけで見分けるとき、ロゴのない区間が対象の区間の端からこれ以内なら端まで広げる（秒） */
const LOGO_EDGE = 10;
/** ロゴと無音で見分けるとき、15 秒おきの無音が対象の区間の端からこれ以内なら端まで広げる（秒） */
const COMBINED_EDGE = 60;
/** ロゴがない区間がこれより長ければ、CM が 1 回で続いているとはみなさない（秒。番組の中のコーナーなど） */
const LOGO_CM_MAX = 480;
/**
 * 15 秒おきの無音が並ばなくても、ロゴがないこの長さ（秒）の区間の両端が切れ目の無音で、
 * 両端の間が 15 秒の倍数（CM_PAIR_TOLERANCE 秒のずれまで）なら CM にする（90 秒と 30 秒の CM など）
 */
const PAIR_CM_MIN = 45;
const PAIR_CM_MAX = 180;
const CM_PAIR_TOLERANCE = 1;
/** ロゴの消えた・出たところから、これ以内（秒）にある 15 秒おきの無音の端に CM の端を合わせる */
const CHAIN_REACH = 25;
/** ロゴがはっきり出ているとみなす度合い（上位 25% の度合いに対する割合） */
const LOGO_CLEAR_RATIO = 0.7;
/** ロゴと無音で見分けた CM の間がこれ以内なら、1 回の CM としてつなげる（秒。CM 1 本より短い） */
const COMBINED_JOIN_GAP = 15;
/**
 * 録画は番組の数秒前から始まるので、先頭のこれ以内（秒）にある切れ目の無音までは前の枠の CM とみなす。
 * 切れ目の無音は HEAD_SILENCE_MIN 秒以上のもの
 */
const HEAD_MAX = 10;
const HEAD_SILENCE_MIN = 0.5;

const isCmGap = (gap: number) => {
  const multiple = Math.round(gap / CM_UNIT);
  return (
    multiple >= 1 &&
    multiple <= CM_MAX_MULTIPLE &&
    Math.abs(gap - multiple * CM_UNIT) <= CM_TOLERANCE
  );
};

/** CM の切れ目の候補（無音の真ん中の時刻、時刻順）。minDuration 秒以上の無音を使う */
export const cmBoundaries = (signals: CmSignals, minDuration = BOUNDARY_MIN): number[] =>
  signals.silences
    .filter(([from, to]) => to - from >= minDuration && to - from <= BOUNDARY_MAX)
    .map(([from, to]) => (from + to) / 2)
    .sort((a, b) => a - b);

/**
 * 切れ目が 15 秒の倍数の間隔で MIN_BOUNDARIES 個以上続くところを CM にする。
 * 間隔が合わない切れ目（CM の中の無音など）は飛ばして、次に合うものへつなぐ
 */
export const chainBoundaries = (boundaries: readonly number[]): Span[] => {
  const ranges: Span[] = [];
  const used = new Set<number>();
  for (let i = 0; i < boundaries.length; i++) {
    if (used.has(i)) continue;
    const chain = [i];
    for (let last = i; ; ) {
      let next = -1;
      for (let j = last + 1; j < boundaries.length; j++) {
        const gap = boundaries[j] - boundaries[last];
        if (gap > CM_UNIT * CM_MAX_MULTIPLE + CM_TOLERANCE) break;
        if (isCmGap(gap)) {
          next = j;
          break;
        }
      }
      if (next < 0) break;
      chain.push(next);
      last = next;
    }
    if (chain.length < MIN_BOUNDARIES) continue;
    for (const k of chain) used.add(k);
    ranges.push({ from: boundaries[chain[0]], to: boundaries[chain[chain.length - 1]] });
  }
  return mergeSpans(ranges);
};

/**
 * CM を、前後 EXTEND_GAP 秒以内にある長い無音（anchors）まで広げる。広げた先からさらに広げる。
 * 対象の区間（span）の端から EDGE 秒以内なら端まで広げる
 */
export const extendSpans = (
  ranges: readonly Span[],
  anchors: readonly number[],
  span: Span,
): Span[] =>
  mergeSpans(
    ranges.map((r) => {
      let { from, to } = r;
      for (;;) {
        const earlier = anchors.filter((a) => a < from && from - a <= EXTEND_GAP);
        if (earlier.length === 0) break;
        from = Math.min(...earlier);
      }
      for (;;) {
        const later = anchors.filter((a) => a > to && a - to <= EXTEND_GAP);
        if (later.length === 0) break;
        to = Math.max(...later);
      }
      if (from - span.from <= EDGE) from = span.from;
      if (span.to - to <= EDGE) to = span.to;
      return { from, to };
    }),
  );

/** 重なる・gap 秒以内で接する区間をつなげる */
export const mergeSpans = (spans: readonly Span[], gap = 1): Span[] => {
  const sorted = [...spans].sort((a, b) => a.from - b.from);
  const out: Span[] = [];
  for (const s of sorted) {
    const last = out[out.length - 1];
    if (last && s.from <= last.to + gap) last.to = Math.max(last.to, s.to);
    else out.push({ ...s });
  }
  return out;
};

/** 並べ替えた v の p パーセンタイル（間を線形に補う） */
const percentile = (sorted: readonly number[], p: number) => {
  const i = (p / 100) * (sorted.length - 1);
  const lo = Math.floor(i);
  const hi = Math.min(lo + 1, sorted.length - 1);
  return sorted[lo] + (sorted[hi] - sorted[lo]) * (i - lo);
};

/**
 * ロゴがない区間（秒。対象の区間の先頭から）。度合いをならしてから、上位 25% の度合いの半分を下回るところを
 * LOGO_ABSENT_MIN 秒以上続くものだけ返す。ロゴが見つからなければ空
 */
export const logoAbsentRuns = (logo: readonly number[]): Span[] => {
  if (logo.length === 0) return [];
  const half = Math.floor(LOGO_SMOOTH / 2);
  const smoothed = logo.map((_, i) => {
    const w: number[] = [];
    for (let k = i - half; k <= i + half; k++)
      w.push(logo[Math.min(Math.max(k, 0), logo.length - 1)]);
    return w.sort((a, b) => a - b)[half];
  });
  const threshold =
    percentile(
      [...smoothed].sort((a, b) => a - b),
      75,
    ) * LOGO_ABSENT_RATIO;
  const runs: Span[] = [];
  let start = -1;
  for (let i = 0; i <= smoothed.length; i++) {
    const absent = i < smoothed.length && smoothed[i] < threshold;
    if (absent && start < 0) start = i;
    if (!absent && start >= 0) {
      if (i - start >= LOGO_ABSENT_MIN) runs.push({ from: start, to: i });
      start = -1;
    }
  }
  return runs;
};

/** t から SNAP 秒以内で、いちばん近い切れ目。なければ undefined */
const snap = (t: number, boundaries: readonly number[]) => {
  let best: number | undefined;
  for (const b of boundaries) {
    if (Math.abs(b - t) <= SNAP && (best === undefined || Math.abs(b - t) < Math.abs(best - t)))
      best = b;
  }
  return best;
};

/** 隙間が LOGO_JOIN_GAP 秒以内の区間をつなげる（CM の切れ目で一瞬ロゴが映るなど） */
const joinRuns = (runs: readonly Span[]): Span[] => {
  const out: Span[] = [];
  for (const r of runs) {
    const last = out[out.length - 1];
    if (last && r.from - last.to <= LOGO_JOIN_GAP) last.to = r.to;
    else out.push({ ...r });
  }
  return out;
};

/**
 * ロゴだけで見分ける。ロゴがない LOGO_CM_MIN 秒以上の区間を、近くの切れ目の無音に合わせて CM にする
 */
const logoOnly = (runs: readonly Span[], boundaries: readonly number[], span: Span): Span[] =>
  mergeSpans(
    runs
      .filter((r) => r.to - r.from >= LOGO_CM_MIN)
      .map((r) => {
        const from = span.from + r.from;
        const to = span.from + r.to;
        return {
          from: from - span.from <= LOGO_EDGE ? span.from : (snap(from, boundaries) ?? from),
          to: span.to - to <= LOGO_EDGE ? span.to : (snap(to, boundaries) ?? to),
        };
      }),
  );

/**
 * ロゴと 15 秒おきの無音を合わせて見分ける。ロゴがない LOGO_CM_MIN 秒以上の区間のうち、15 秒おきの無音（chains）と
 * 重なるものだけを CM にする（ニュースの VTR などでロゴが消えたところを除く）。
 * 端はロゴの消えた・出た時刻の近くの切れ目に合わせ、なければ 15 秒おきの無音の端にする。
 * ロゴがない区間が LOGO_CM_MAX 秒より長ければ、中の 15 秒おきの無音を 1 つずつ CM にする（間の本編を CM にしない）。
 * 15 秒おきの無音と重ならなくても、両端が 15 秒の倍数だけ離れた切れ目なら CM にする
 */
/** watermark の from〜to 秒（対象の区間の時刻）の度合いの中央値 */
const watermarkMedian = (watermark: readonly number[], span: Span, from: number, to: number) => {
  const v: number[] = [];
  for (let t = Math.floor(from); t < to; t++) v.push(watermark[Math.floor(t - span.from)] ?? 0);
  return v.length > 0
    ? percentile(
        v.sort((a, b) => a - b),
        50,
      )
    : 0;
};

/** 局のウォーターマークが from〜to 秒の間は出ておらず、to 秒ではっきり戻ったか（CM が to 秒まで続いた） */
const watermarkReturnsAt = (watermark: readonly number[], span: Span, from: number, to: number) =>
  watermark.length > 0 &&
  watermarkMedian(watermark, span, from, to) <= WATERMARK_OFF &&
  watermarkMedian(watermark, span, to, to + WATERMARK_AFTER) >= WATERMARK_ON;

/**
 * 録画の終わりまでロゴが消えている区間が、録画の終わりで切れた CM か。録画の終わりは切れ目の無音にならないので、
 * 15 秒おきの無音が MIN_BOUNDARIES 個に届かないことがある。始まりの切れ目から 15 秒の倍数の位置にもう 1 つ切れ目があり、
 * 局のウォーターマークも（あれば）消えていれば CM とみなす
 */
const tailCm = (
  start: number,
  boundaries: readonly number[],
  watermark: readonly number[],
  span: Span,
) =>
  span.to - start >= PAIR_CM_MIN &&
  boundaries.some((b) => b > start && b < span.to && isCmGap(b - start)) &&
  (watermark.length === 0 || watermarkMedian(watermark, span, start, span.to) <= WATERMARK_OFF);

/**
 * 見分け方 D。ロゴが消えている区間を CM の候補にし、切れ目（無音）の並びで端を決める。
 * ロゴが LOGO_CM_MIN 秒以上消えている区間ごとに、次の 3 つのどれかで CM の区間を決める（cmsignal/detect.go の combinedCM と同じ）。
 * - 区間に 15 秒おきの切れ目の並び（chains）がない: 両端を切れ目に合わせ、長さが 15 秒の倍数の CM なら残す。
 *   終わりが切れ目に合わず、録画の終わりまで消えているなら、録画の終わりで切れた CM か（tailCm）を見る
 * - LOGO_CM_MAX 秒より長い（CM が 1 回で続いているとはみなさない。番組の中のコーナーなど）: 切れ目の並びそのものを CM とする
 * - それ以外: 端を切れ目に合わせ（合わなければ切れ目の並びの端）、近くの切れ目の並びの端まで広げるか縮める。
 *   広げるのは、広げる区間にロゴがはっきり出ていないときだけ。終わりを縮めるのは、縮める区間でウォーターマークが
 *   消えていて、そのすぐあとに戻っている（そこが CM の終わり）ときを除く
 * 最後に、近い区間をつなぐ
 */
const combined = (
  logo: readonly number[],
  watermark: readonly number[],
  chains: readonly Span[],
  boundaries: readonly number[],
  span: Span,
): Span[] => {
  const runs = logoAbsentRuns(logo);
  const high = percentile(
    [...logo].sort((a, b) => a - b),
    75,
  );
  /** from〜to 秒（対象の区間の時刻）にロゴがはっきり出ているか */
  const logoClear = (from: number, to: number) => {
    const v = logo
      .slice(Math.floor(from - span.from), Math.ceil(to - span.from))
      .sort((a, b) => a - b);
    return v.length > 0 && percentile(v, 50) >= high * LOGO_CLEAR_RATIO;
  };
  const out: Span[] = [];
  for (const r of joinRuns(runs)) {
    if (r.to - r.from < LOGO_CM_MIN) continue;
    const from = span.from + r.from;
    const to = span.from + r.to;
    const atStart = from - span.from <= LOGO_EDGE;
    const atEnd = span.to - to <= LOGO_EDGE;
    const inside = chains
      .filter((c) => c.from < to + SNAP && c.to > from - SNAP)
      .map((c) => ({ from: Math.max(c.from, from - SNAP), to: Math.min(c.to, to + SNAP) }));
    if (inside.length === 0) {
      const start = snap(from, boundaries);
      const end = snap(to, boundaries);
      if (start === undefined) continue;
      if (end === undefined) {
        if (atEnd && tailCm(start, boundaries, watermark, span))
          out.push({ from: start, to: span.to });
        continue;
      }
      const length = end - start;
      const multiple = Math.round(length / CM_UNIT);
      if (
        length >= PAIR_CM_MIN &&
        length <= PAIR_CM_MAX &&
        Math.abs(length - multiple * CM_UNIT) <= CM_PAIR_TOLERANCE
      )
        out.push({ from: start, to: end });
      continue;
    }
    const first = inside[0].from;
    const last = inside[inside.length - 1].to;
    const snappedStart = snap(from, boundaries);
    const snappedEnd = snap(to, boundaries);
    const start =
      snappedStart ?? (atStart && first - span.from <= COMBINED_EDGE ? span.from : first);
    const end = snappedEnd ?? (atEnd && span.to - last <= COMBINED_EDGE ? span.to : last);
    if (to - from > LOGO_CM_MAX) {
      // 長いロゴなしの区間の端は当てにしないので、15 秒おきの無音のすぐそばの切れ目にだけ合わせる
      out.push(...inside);
      if (first - start <= SNAP) out[out.length - inside.length].from = Math.min(start, first);
      if (end - last <= SNAP) out[out.length - 1].to = Math.max(end, last);
    } else {
      // ロゴの消えた・出たところの切れ目があればそこを端にする
      let cmFrom = snappedStart ?? Math.min(start, first);
      let cmTo = snappedEnd ?? Math.max(end, last);
      // 15 秒おきの無音の端が近くにあれば、そちらに合わせる。
      // ロゴが消えたままでも、15 秒おきの無音より外は提供やオープニングのことが多い。
      // 15 秒おきの無音がロゴの消える前から始まっていても、その間にロゴがはっきり出ていなければ CM
      const near = chains.filter((c) => c.from < to + CHAIN_REACH && c.to > from - CHAIN_REACH);
      if (near.length > 0) {
        const chainFrom = near[0].from;
        const chainTo = near[near.length - 1].to;
        // 録画の端までロゴが消えていれば、端の切れ目は録れていないので縮めない
        if (!atStart && Math.abs(chainFrom - cmFrom) <= CHAIN_REACH) {
          if (chainFrom > cmFrom || !logoClear(chainFrom, cmFrom)) cmFrom = chainFrom;
        }
        if (!atEnd && Math.abs(chainTo - cmTo) <= CHAIN_REACH) {
          // 局のウォーターマークが CM の終わりまで消えていて、そこで戻っていれば、縮めない（CM がそこまで続いた）
          if (
            chainTo < cmTo
              ? !watermarkReturnsAt(watermark, span, chainTo, cmTo)
              : !logoClear(cmTo, chainTo)
          )
            cmTo = chainTo;
        }
      }
      out.push({ from: cmFrom, to: cmTo });
    }
  }
  return mergeSpans(out, COMBINED_JOIN_GAP);
};

/**
 * 録画の先頭の、前の枠の CM の残り（番組の途中から録れた録画では見ない）。先頭から HEAD_MAX 秒以内に切れ目の無音があり、そこまでロゴが消えていれば、
 * 先頭からその無音までを CM にする。録画の始まりの余白（数秒）が前の枠の CM にかかったもの。
 * 録画の終わりの余白は 1〜2 秒ほどで、切れ目の無音にもかかっていないので見ない
 */
const headCm = (signals: CmSignals, span: Span): Span[] => {
  const logo = signals.logo ?? [];
  const silence = signals.silences
    .filter(([from, to]) => to - from >= HEAD_SILENCE_MIN && to - from <= BOUNDARY_MAX)
    .map(([from, to]) => (from + to) / 2)
    .sort((a, b) => a - b)
    .find((t) => t > span.from);
  if (silence === undefined || silence - span.from > HEAD_MAX || logo.length === 0) return [];
  const head = logo.slice(0, Math.floor(silence - span.from)).sort((a, b) => a - b);
  const threshold =
    percentile(
      [...logo].sort((a, b) => a - b),
      75,
    ) * LOGO_ABSENT_RATIO;
  if (head.length === 0 || percentile(head, 50) >= threshold) return [];
  return [{ from: span.from, to: silence }];
};

/** ウォーターマークが CM の中でほぼ出ていないとみなす度合いと、戻ったとみなす度合い */
const WATERMARK_OFF = 0.1;
const WATERMARK_ON = 0.4;
/**
 * ウォーターマークが戻ったところで CM を詰めるのは、CM の終わりからこれ以内（秒）。
 * 始まりは詰めない（CM に入ってもしばらくウォーターマークが残る局がある）
 */
const WATERMARK_REACH = 30;
/** ウォーターマークが戻る直前に、これだけ（秒）出ていなければ、CM から切り替わったとみなす */
const WATERMARK_BEFORE = 10;
/** ウォーターマークが戻ったとみなすのに、戻ってから見る長さ（秒） */
const WATERMARK_AFTER = 3;

/**
 * CM の終わりの近くで局のウォーターマークが戻っていれば、そこまで CM を詰める（提供やオープニングでは番組ロゴが
 * 消えたままでも、局のウォーターマークは出ている）。戻る直前にほぼ 0 のときだけ使う
 * （テロップで隠れる番組では、0 と 1 の間で揺れて当てにならない）
 */
const trimByWatermark = (ranges: readonly Span[], watermark: readonly number[], span: Span) => {
  if (watermark.length === 0) return [...ranges];
  const at = (t: number) => watermark[Math.floor(t - span.from)] ?? 0;
  return ranges.map((r) => {
    // 終わりの端から内側へ、ウォーターマークが出ている間をたどる
    let cut = r.to;
    for (let t = Math.ceil(r.to) - 1; t > r.to - WATERMARK_REACH && at(t) >= WATERMARK_ON; t--)
      cut = t;
    // 戻る直前は出ていない（CM からはっきり切り替わった）ときだけ詰める
    if (
      cut >= r.to ||
      cut - r.from < WATERMARK_REACH ||
      watermarkMedian(watermark, span, cut - WATERMARK_BEFORE, cut) > WATERMARK_OFF
    )
      return r;
    return { from: r.from, to: cut };
  });
};

/**
 * 見分け方 logic で CM の区間を決める。span は対象の区間（録画はファイルの全体、ライブは解析した区間）。
 * lateStart は、録画が番組の途中から始まっている（先頭は前の枠ではない）
 * - silence（A）: 15 秒の倍数の間隔で並ぶ無音
 * - extended（B）: A を、前後の長い無音（番宣の入り）と対象の区間の端まで広げる
 * - logo（C）: 局ロゴが 30 秒以上消えたところ
 * - combined（D）: C のうち A と重なるところ。端は C の端の近くの切れ目に合わせる
 * - combinedEdges（E）: D に、録画の先頭の前の枠の CM の残り（数秒）を足す
 */
export const detectCm = (
  logic: CmLogic,
  signals: CmSignals,
  span: Span,
  { lateStart = false }: { lateStart?: boolean } = {},
): Span[] => {
  const boundaries = cmBoundaries(signals);
  const chains = chainBoundaries(boundaries);
  switch (logic) {
    case 'silence':
      return chains;
    case 'extended':
      return extendSpans(chains, cmBoundaries(signals, ANCHOR_MIN), span);
    case 'logo':
      return logoOnly(logoAbsentRuns(signals.logo ?? []), boundaries, span);
    case 'combined':
      return trimByWatermark(
        combined(signals.logo ?? [], signals.watermark ?? [], chains, boundaries, span),
        signals.watermark ?? [],
        span,
      );
    case 'combinedEdges':
      return mergeSpans(
        [
          ...trimByWatermark(
            combined(signals.logo ?? [], signals.watermark ?? [], chains, boundaries, span),
            signals.watermark ?? [],
            span,
          ),
          ...(lateStart ? [] : headCm(signals, span)),
        ],
        COMBINED_JOIN_GAP,
      );
  }
};
