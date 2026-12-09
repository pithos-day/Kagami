/**
 * データ放送を開いたときに、d ボタンを自動で押すかを決める。
 *
 * 多くの局は文書を隠したまま d ボタンを待つが、どの文書で押せばよいかは局ごとに違う。
 * 最初の文書（startup.bml）は d ボタンを受けずに、準備ができてから次の文書を開くことが多い。
 * また、表示されたあとに押すと、データ放送が閉じて最初の文書に戻ってしまう。
 * 押したことで次の文書が開いたのかは外から分からないので、時間で決める:
 * - 文書を開いてから SETTLE_MS のあいだ次の文書が開かず、隠れたままなら押す
 * - 押したあとは COOLDOWN_MS あける（押して開いた文書が、絵を読み込んで見えるまで待つ）
 * - 見えているあいだは押さない。押しても見えない文書のために、1 つの文書で押すのは MAX_PRESSES 回まで
 *   （最初の文書が準備に時間をかける局もあるので、文書ごとに数える）
 * - 一度見えたあとで、隠れた文書を開いたまま RESETTLE_MS たったら（番組が変わって最初の文書に戻ったなど）、また押す。
 *   見える文書どうしを移るときも一瞬隠れるので、長めに待つ
 */
export const SETTLE_MS = 1000;
export const RESETTLE_MS = 3000;
export const COOLDOWN_MS = 5000;
export const MAX_PRESSES = 4;

type Clock = {
  now: () => number;
  setTimeout: (f: () => void, ms: number) => number;
  clearTimeout: (id: number) => void;
};

const browserClock: Clock = {
  now: () => performance.now(),
  setTimeout: (f, ms) => window.setTimeout(f, ms),
  clearTimeout: (id) => window.clearTimeout(id),
};

export const createAutoDataButton = (press: () => void, clock: Clock = browserClock) => {
  let invisible = true;
  let shown = false;
  let done = false;
  let presses = 0;
  let loadedAt: number | undefined;
  let pressedAt = Number.NEGATIVE_INFINITY;
  let timer: number | undefined;

  const cancel = () => {
    if (timer !== undefined) clock.clearTimeout(timer);
    timer = undefined;
  };

  // 文書が落ち着き、前に押してから時間がたったら押す
  const schedule = () => {
    cancel();
    if (done || loadedAt === undefined) return;
    const at = Math.max(loadedAt + (shown ? RESETTLE_MS : SETTLE_MS), pressedAt + COOLDOWN_MS);
    timer = clock.setTimeout(
      () => {
        timer = undefined;
        if (done || !invisible) return;
        pressedAt = clock.now();
        presses++;
        press();
        if (presses < MAX_PRESSES) schedule();
      },
      Math.max(0, at - clock.now()),
    );
  };

  return {
    /** 文書を開いた */
    onLoad: () => {
      if (done) return;
      loadedAt = clock.now();
      presses = 0;
      schedule();
    },
    /** 文書の表示・非表示が変わった */
    onInvisible: (value: boolean) => {
      invisible = value;
      if (!value) {
        shown = true;
        cancel();
      }
    },
    dispose: () => {
      done = true;
      cancel();
    },
  };
};
