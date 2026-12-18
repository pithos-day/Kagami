import { describe, expect, it } from 'vitest';
import {
  freshThumbnail,
  nextProgramEnd,
  onAirItems,
  onAirProgram,
  programProgress,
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

  it('チャンネル一覧がまだなければ放送中のものだけ', () => {
    expect(onAirItems([{ channel: tvh, programs: [news] }], undefined, at(10), filter)).toEqual([
      { channel: tvh, program: news },
    ]);
  });
});

describe('freshThumbnail', () => {
  const thumbnails = [
    { channelId: 1, at: at(35) },
    { channelId: 2, at: at(29) },
  ];

  it('いまの番組が始まってから取ったものを返す', () => {
    expect(freshThumbnail(thumbnails, 1, drama)).toBe(thumbnails[0]);
    expect(freshThumbnail([{ channelId: 1, at: at(30) }], 1, drama)).toBeDefined();
  });

  it('いまの番組が始まる前に取ったものは、前の番組の絵なので返さない', () => {
    expect(freshThumbnail(thumbnails, 2, drama)).toBeUndefined();
  });

  it('放送休止中・まだ取れていない・一覧がまだないときは返さない', () => {
    expect(freshThumbnail(thumbnails, 1, undefined)).toBeUndefined();
    expect(freshThumbnail(thumbnails, 3, drama)).toBeUndefined();
    expect(freshThumbnail(undefined, 1, drama)).toBeUndefined();
  });
});
