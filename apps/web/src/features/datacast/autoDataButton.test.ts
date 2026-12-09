import { describe, expect, it } from 'vitest';
import {
  COOLDOWN_MS,
  createAutoDataButton,
  MAX_PRESSES,
  RESETTLE_MS,
  SETTLE_MS,
} from './autoDataButton.ts';

/** 手で進める時計 */
const fakeClock = () => {
  let time = 0;
  let next = 1;
  const timers = new Map<number, { at: number; f: () => void }>();
  const clock = {
    now: () => time,
    setTimeout: (f: () => void, ms: number) => {
      const id = next++;
      timers.set(id, { at: time + ms, f });
      return id;
    },
    clearTimeout: (id: number) => {
      timers.delete(id);
    },
    /** ms 進める。途中で期限が来たタイマーを順に動かす */
    advance: (ms: number) => {
      const end = time + ms;
      for (;;) {
        const due = [...timers].filter(([, t]) => t.at <= end).sort((a, b) => a[1].at - b[1].at)[0];
        if (!due) break;
        timers.delete(due[0]);
        time = due[1].at;
        due[1].f();
      }
      time = end;
    },
  };
  return clock;
};

const setup = () => {
  const clock = fakeClock();
  let presses = 0;
  const auto = createAutoDataButton(() => presses++, clock);
  return { clock, auto, presses: () => presses };
};

describe('createAutoDataButton', () => {
  it('文書が落ち着いて隠れたままなら押す', () => {
    const { clock, auto, presses } = setup();
    auto.onLoad();
    auto.onInvisible(true);
    clock.advance(SETTLE_MS - 1);
    expect(presses()).toBe(0);
    clock.advance(1);
    expect(presses()).toBe(1);
  });

  it('すぐに次の文書が開くあいだは押さない（最初の文書から次の文書へ進む途中）', () => {
    const { clock, auto, presses } = setup();
    auto.onLoad();
    clock.advance(SETTLE_MS / 2);
    auto.onLoad();
    clock.advance(SETTLE_MS / 2);
    expect(presses()).toBe(0);
    clock.advance(SETTLE_MS / 2);
    expect(presses()).toBe(1);
  });

  it('押して開いた文書が見えるまでは、続けて押さない（見えた直後に押すと閉じてしまう）', () => {
    const { clock, auto, presses } = setup();
    auto.onLoad();
    clock.advance(SETTLE_MS);
    expect(presses()).toBe(1);
    // d ボタンで次々に文書が開き、最後の文書が絵を読み込んでから見える
    auto.onLoad();
    clock.advance(10);
    auto.onLoad();
    clock.advance(COOLDOWN_MS - 100);
    expect(presses()).toBe(1);
    auto.onInvisible(false);
    clock.advance(COOLDOWN_MS * 3);
    expect(presses()).toBe(1);
  });

  it('押しても見えなければ、間をあけてまた押す（最初の文書が d ボタンを受けず、自分で次の文書を開く局）', () => {
    const { clock, auto, presses } = setup();
    auto.onLoad();
    clock.advance(SETTLE_MS);
    expect(presses()).toBe(1);
    clock.advance(200);
    auto.onLoad(); // 押したのとは関係なく開いた、d ボタンを待つ文書
    clock.advance(SETTLE_MS);
    expect(presses()).toBe(1);
    clock.advance(COOLDOWN_MS);
    expect(presses()).toBe(2);
    auto.onInvisible(false);
    clock.advance(COOLDOWN_MS * 3);
    expect(presses()).toBe(2);
  });

  it('いつまでも見えなければ、決めた回数で押すのをやめる。次の文書が開いたらまた押す', () => {
    const { clock, auto, presses } = setup();
    auto.onLoad();
    clock.advance((SETTLE_MS + COOLDOWN_MS) * (MAX_PRESSES + 3));
    expect(presses()).toBe(MAX_PRESSES);
    // 最初の文書が準備を終えて、d ボタンを待つ文書を開いた
    auto.onLoad();
    clock.advance(SETTLE_MS);
    expect(presses()).toBe(MAX_PRESSES + 1);
  });

  it('見えているあいだと、見える文書どうしを移るあいだは押さない', () => {
    const { clock, auto, presses } = setup();
    auto.onLoad();
    auto.onInvisible(false);
    clock.advance(COOLDOWN_MS);
    expect(presses()).toBe(0);
    // 次の文書は開いた直後は隠れていて、絵を読み込んでから見える
    auto.onLoad();
    auto.onInvisible(true);
    clock.advance(RESETTLE_MS - 1);
    auto.onInvisible(false);
    clock.advance(COOLDOWN_MS * 3);
    expect(presses()).toBe(0);
  });

  it('見えたあとで隠れた文書に戻ったら（番組が変わったなど）、長めに待ってまた押す', () => {
    const { clock, auto, presses } = setup();
    auto.onLoad();
    auto.onInvisible(false);
    clock.advance(COOLDOWN_MS);
    auto.onLoad();
    auto.onInvisible(true);
    clock.advance(RESETTLE_MS - 1);
    expect(presses()).toBe(0);
    clock.advance(1);
    expect(presses()).toBe(1);
  });

  it('外したら押さない', () => {
    const { clock, auto, presses } = setup();
    auto.onLoad();
    auto.dispose();
    clock.advance(SETTLE_MS);
    expect(presses()).toBe(0);
  });
});
