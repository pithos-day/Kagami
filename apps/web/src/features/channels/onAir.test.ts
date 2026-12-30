import { describe, expect, it } from 'vitest';
import {
  nextProgramEnd,
  onAirItems,
  onAirProgram,
  pinThumbnails,
  programProgress,
  THUMBNAIL_SETTLE_MS,
} from './onAir.ts';

const at = (minute: number) => Date.UTC(2026, 11, 7, 12, minute);
const news = { name: 'ニュース', startAt: at(0), endAt: at(30) };
const drama = { name: 'ドラマ', startAt: at(30), endAt: at(60) };

describe('onAirProgram', () => {
  it('いまの時刻を含む番組を返す', () => {
    expect(onAirProgram([news, drama], at(10))).toBe(news);
    expect(onAirProgram([news, drama], at(30))).toBe(drama);
  });

  it('番組が終わって次の番組がまだないときは、最後に始まった番組を返す', () => {
    expect(onAirProgram([news], at(31))).toBe(news);
  });

  it('手元の時刻ではまだ始まっていない番組しかないときは、一番早く始まる番組を返す', () => {
    expect(onAirProgram([drama], at(29))).toBe(drama);
  });

  it('番組がなければ undefined', () => {
    expect(onAirProgram([], at(10))).toBeUndefined();
  });
});

describe('programProgress', () => {
  it('進み具合を 0〜1 で返し、終わった番組は 1 で止める', () => {
    expect(programProgress(news, at(15))).toBe(0.5);
    expect(programProgress(news, at(45))).toBe(1);
    expect(programProgress(news, at(-5))).toBe(0);
  });
});

describe('nextProgramEnd', () => {
  it('取得したあとに終わる番組のうち、一番早い終わりを返す', () => {
    expect(nextProgramEnd([drama, news], at(10))).toBe(at(30));
  });

  it('取得した時点で終わっている番組は数えない', () => {
    expect(nextProgramEnd([news, drama], at(30))).toBe(at(60));
    expect(nextProgramEnd([news], at(30))).toBeUndefined();
  });
});

describe('onAirItems', () => {
  const hbc = { id: 1 };
  const tvh = { id: 2 };
  const tvhSub = { id: 3 };
  const filter = { isShown: (id: number) => id !== 3, isMain: (id: number) => id !== 3 };

  it('放送中の番組表にない本チャンネルは、番組なしでチャンネル一覧の順に入れる', () => {
    const items = onAirItems(
      [{ channel: hbc, programs: [news] }],
      [hbc, tvh, tvhSub],
      at(10),
      filter,
    );
    expect(items).toEqual([{ channel: hbc, program: news }, { channel: tvh }]);
  });

  it('出さない設定のチャンネルは放送中でも入れない', () => {
    const items = onAirItems(
      [{ channel: tvhSub, programs: [news] }],
      [hbc, tvhSub],
      at(10),
      filter,
    );
    expect(items).toEqual([{ channel: hbc }]);
  });

  it('隠した本チャンネルは、放送休止中としても入れない', () => {
    const items = onAirItems([], [hbc, tvh], at(10), {
      isShown: (id) => id !== hbc.id,
      isMain: () => true,
    });
    expect(items).toEqual([{ channel: tvh }]);
  });

  it('チャンネル一覧がまだなければ放送中のものだけ', () => {
    expect(onAirItems([{ channel: tvh, programs: [news] }], undefined, at(10), filter)).toEqual([
      { channel: tvh, program: news },
    ]);
  });
});

describe('pinThumbnails', () => {
  const programs = [{ channelId: 1, startAt: drama.startAt }];
  const none = new Map<number, never>();

  it('番組が始まって少したってから取ったものを、その番組の 1 枚にする', () => {
    const late = { channelId: 1, at: drama.startAt + THUMBNAIL_SETTLE_MS };
    expect(pinThumbnails(none, [late], programs).get(1)).toEqual({
      thumbnail: late,
      programStartAt: drama.startAt,
    });
  });

  it('同じ番組のあいだは、取り直されても前に選んだもののままにする', () => {
    const first = { channelId: 1, at: at(33) };
    const pinned = pinThumbnails(none, [first], programs);
    const next = pinThumbnails(pinned, [{ channelId: 1, at: at(34) }], programs);
    expect(next.get(1)?.thumbnail).toBe(first);
    // 一覧から消えても（取り直せず古くなったなど）、出しているものは残す
    expect(pinThumbnails(pinned, [], programs).get(1)?.thumbnail).toBe(first);
  });

  it('番組が変わっても、新しい番組の 1 枚が届くまでは前のもののままにする', () => {
    const first = { channelId: 1, at: at(33) };
    const pinned = pinThumbnails(none, [first], programs);
    const changed = [{ channelId: 1, startAt: at(60) }];
    // 始まった直後に取り直されたものには替えない
    const early = pinThumbnails(pinned, [{ channelId: 1, at: at(61) }], changed);
    expect(early.get(1)?.thumbnail).toBe(first);
    const settled = { channelId: 1, at: at(62) };
    expect(pinThumbnails(early, [settled], changed).get(1)).toEqual({
      thumbnail: settled,
      programStartAt: at(60),
    });
  });

  it('ページを開いたときに番組の 1 枚がまだなければ、届いているものを仮に出し、届いたら 1 回だけ替える', () => {
    const early = { channelId: 1, at: drama.startAt + 1000 };
    const opened = pinThumbnails(none, [early], programs);
    expect(opened.get(1)).toEqual({ thumbnail: early });
    // 仮のものも、取り直されるたびには替えない
    const still = pinThumbnails(opened, [{ channelId: 1, at: drama.startAt + 61_000 }], programs);
    expect(still.get(1)?.thumbnail).toBe(early);
    const settled = { channelId: 1, at: drama.startAt + THUMBNAIL_SETTLE_MS };
    expect(pinThumbnails(still, [settled], programs).get(1)?.thumbnail).toBe(settled);
  });

  it('まだ 1 枚も届いていないチャンネルと、放送休止中（番組なし）のチャンネルには出さない', () => {
    expect(pinThumbnails(none, undefined, programs).size).toBe(0);
    expect(pinThumbnails(none, [{ channelId: 2, at: at(40) }], programs).size).toBe(0);
    const pinned = pinThumbnails(none, [{ channelId: 1, at: at(33) }], programs);
    expect(pinThumbnails(pinned, [{ channelId: 1, at: at(34) }], []).size).toBe(0);
  });
});
