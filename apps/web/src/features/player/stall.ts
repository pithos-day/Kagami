/** プレイリストのセグメント（hls.js の Fragment のうち、音声の抜けを見分けるのに使うところ） */
export type StallFragment = {
  start: number;
  duration: number;
  /** 読み込んだセグメントに入っていたストリーム。読み込む前は空 */
  elementaryStreams: { audio?: unknown; video?: unknown };
};

/** 再生が進まなくなってから、音声の抜けを飛ばすまで（ミリ秒） */
export const SKIP_AFTER_MS = 1500;
/** 再生が進まなくなってから、止まっていると知らせるまで（ミリ秒） */
export const REPORT_AFTER_MS = 5000;

/** 読み込んだのに音声が入っていなかった（映像だけの）セグメント */
const missingAudio = (f: StallFragment) =>
  Boolean(f.elementaryStreams.video) && !f.elementaryStreams.audio;

/**
 * 音声の抜けた（映像だけの）セグメントで再生が止まっているとき、次に再生を試す位置（秒）。そうでなければ undefined。
 *
 * ブラウザは映像と音声がそろった区間しか再生できないので、映像だけのセグメントの手前で止まる。
 * hls.js はそのセグメントを読み込み済みとして扱い、読み直しも先へ進めることもしない。
 * 音声の抜けを見つけたときだけ飛ばし、通信が遅くて止まっているだけのときは hls.js に任せる。
 * 飛ばした先のセグメントにも音声がなければ、また止まったときに次へ進む
 */
export const audioGapSkipTarget = (
  currentTime: number,
  fragments: readonly StallFragment[],
): number | undefined => {
  // 音声のない配信なら、映像だけでも再生できる
  if (!fragments.some((f) => f.elementaryStreams.audio)) return undefined;
  const current = fragments.findIndex((f) => currentTime < f.start + f.duration);
  if (current < 0) return undefined;
  // 今の位置のセグメントに音声があれば（途中で音声が切れている）、次のセグメントから見る
  let next = missingAudio(fragments[current] as StallFragment) ? current : current + 1;
  const firstMissing = next;
  while (next < fragments.length && missingAudio(fragments[next] as StallFragment)) next++;
  if (next === firstMissing) return undefined;
  return fragments[next]?.start;
};

type WatchOptions = {
  video: HTMLVideoElement;
  /** 今のプレイリストのセグメント。まだなければ空 */
  fragments: () => readonly StallFragment[];
  /** 止まっているか（REPORT_AFTER_MS 以上進まない）が変わったとき */
  onStallChange?: (stalled: boolean) => void;
  now?: () => number;
};

/** 再生が進んでいるかを見張り、音声の抜けで止まったら先へ進める。止めるときに呼ぶ関数を返す */
export const watchStall = ({
  video,
  fragments,
  onStallChange,
  now = () => performance.now(),
}: WatchOptions): (() => void) => {
  let lastTime = video.currentTime;
  let lastMove = now();
  let stalled = false;
  const check = () => {
    const time = video.currentTime;
    // 一時停止中・終わったあとは止まっているとは言わない
    if (time !== lastTime || video.paused || video.ended) {
      lastTime = time;
      lastMove = now();
      if (stalled) {
        stalled = false;
        onStallChange?.(false);
      }
      return;
    }
    const elapsed = now() - lastMove;
    if (elapsed >= SKIP_AFTER_MS && !video.seeking) {
      const target = audioGapSkipTarget(time, fragments());
      if (target !== undefined) {
        video.currentTime = target;
        lastMove = now();
        return;
      }
    }
    if (elapsed >= REPORT_AFTER_MS && !stalled) {
      stalled = true;
      onStallChange?.(true);
    }
  };
  const id = setInterval(check, 500);
  return () => clearInterval(id);
};
