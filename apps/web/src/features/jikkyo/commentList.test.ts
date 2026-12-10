import { describe, expect, it } from 'vitest';
import { settingDefaults } from '../../lib/settingDefaults.ts';
import {
  commentBadge,
  commentForce,
  commentOrigin,
  commentRowHeight,
  commentsInRanges,
  displayUserId,
  estimateCommentLines,
  lastIndexAtOrBefore,
  parseCommentColumns,
  rawNicoId,
} from './commentList.ts';

const DEFAULT_COMMENT_COLUMNS = settingDefaults['kagami.commentList.columns'];

describe('commentOrigin', () => {
  it('nicolive: で始まればニコニコ実況、それ以外は NX-Jikkyo', () => {
    expect(commentOrigin('nicolive:a:0Bgx0HoNqZfgqUjm')).toBe('niconico');
    expect(commentOrigin('nicolive:27380116')).toBe('niconico');
    expect(commentOrigin('a76ee39aa83054109852fb24d4408592fd422120')).toBe('nx-jikkyo');
  });

  it('ユーザー ID がなければ分からない（古い録画のコメント）', () => {
    expect(commentOrigin(undefined)).toBeUndefined();
    expect(commentOrigin('')).toBeUndefined();
  });
});

describe('rawNicoId', () => {
  it('生 ID のときだけ数字を返す', () => {
    expect(rawNicoId('nicolive:27380116')).toBe('27380116');
    expect(rawNicoId('nicolive:a:0Bgx0HoNqZfgqUjm')).toBeUndefined();
    expect(rawNicoId('a76ee39aa83054109852fb24d4408592fd422120')).toBeUndefined();
    expect(rawNicoId(undefined)).toBeUndefined();
  });
});

describe('displayUserId', () => {
  it('nicolive: を外す', () => {
    expect(displayUserId('nicolive:a:xyz')).toBe('a:xyz');
    expect(displayUserId('nicolive:123')).toBe('123');
    expect(displayUserId('abcdef')).toBe('abcdef');
    expect(displayUserId(undefined)).toBeUndefined();
  });
});

describe('commentBadge', () => {
  it('ニコニコはプレミアム会員か一般会員かで分ける', () => {
    expect(commentBadge({ userId: 'nicolive:a:x', premium: true })).toBe('premium');
    expect(commentBadge({ userId: 'nicolive:123', premium: false })).toBe('general');
    expect(commentBadge({ userId: 'nicolive:123' })).toBe('general');
  });

  it('NX-Jikkyo のコメントと、ユーザー ID のない古いコメント', () => {
    expect(commentBadge({ userId: 'abcdef', premium: false })).toBe('nx-jikkyo');
    expect(commentBadge({})).toBeUndefined();
  });
});

describe('lastIndexAtOrBefore', () => {
  const comments = [{ at: 10 }, { at: 20 }, { at: 20 }, { at: 30 }];

  it('時刻が at 以下の最後のコメント', () => {
    expect(lastIndexAtOrBefore(comments, 20)).toBe(2);
    expect(lastIndexAtOrBefore(comments, 25)).toBe(2);
    expect(lastIndexAtOrBefore(comments, 30)).toBe(3);
    expect(lastIndexAtOrBefore(comments, 99)).toBe(3);
  });

  it('なければ -1', () => {
    expect(lastIndexAtOrBefore(comments, 9)).toBe(-1);
    expect(lastIndexAtOrBefore([], 10)).toBe(-1);
  });
});

describe('commentForce', () => {
  it('再生位置までの 1 分間のコメントを数える', () => {
    const comments = [{ at: 0 }, { at: 30_000 }, { at: 60_000 }, { at: 90_000 }, { at: 150_000 }];
    expect(commentForce(comments, 90_000)).toBe(2);
    expect(commentForce(comments, 60_000)).toBe(2);
    expect(commentForce(comments, 200_000)).toBe(1);
    expect(commentForce(comments, -1)).toBe(0);
  });
});

describe('commentsInRanges', () => {
  const comments = [{ at: 5 }, { at: 10 }, { at: 15 }, { at: 25 }, { at: 40 }];

  it('巻き戻せる区間のコメントだけを時刻順に残す', () => {
    const ranges = [
      { from: 10, to: 20 },
      { from: 30, to: 50 },
    ];
    expect(commentsInRanges(comments, ranges).map((c) => c.at)).toEqual([10, 15, 40]);
  });

  it('区間がなければ出さない', () => {
    expect(commentsInRanges(comments, [])).toEqual([]);
  });
});

describe('parseCommentColumns', () => {
  it('保存していなければ本文と時間だけ', () => {
    expect(parseCommentColumns(null)).toEqual(DEFAULT_COMMENT_COLUMNS);
    expect(DEFAULT_COMMENT_COLUMNS).toEqual({
      no: false,
      icon: false,
      name: false,
      userId: false,
      badge: false,
      time: true,
    });
  });

  it('保存した項目だけ上書きし、壊れた値や知らない項目は無視する', () => {
    expect(parseCommentColumns('{"no":true,"time":false,"badge":"on","text":false}')).toEqual({
      ...DEFAULT_COMMENT_COLUMNS,
      no: true,
      time: false,
    });
    expect(parseCommentColumns('not json')).toEqual(DEFAULT_COMMENT_COLUMNS);
    expect(parseCommentColumns('[true]')).toEqual(DEFAULT_COMMENT_COLUMNS);
  });
});

describe('commentRowHeight', () => {
  it('行の上下の余白（0.5rem）と 1 行ぶん（1.25rem）を足す。0 行でも 1 行ぶんの高さにする', () => {
    expect(commentRowHeight(1, 15)).toBe(26.25);
    expect(commentRowHeight(2, 15)).toBe(45);
    expect(commentRowHeight(0, 16)).toBe(28);
  });
});

describe('estimateCommentLines', () => {
  // 1rem = 16px のとき、本文の文字は 14px
  it('幅に収まれば 1 行', () => {
    expect(estimateCommentLines('草', 200, 16)).toBe(1);
    expect(estimateCommentLines('', 200, 16)).toBe(1);
  });

  it('全角は文字の大きさ、半角はその半分くらいで数えて折り返す', () => {
    // 全角 20 文字 = 280px → 140px の幅なら 2 行
    expect(estimateCommentLines('あ'.repeat(20), 140, 16)).toBe(2);
    // 半角 20 文字 ≒ 154px → 140px の幅なら 2 行、160px なら 1 行
    expect(estimateCommentLines('w'.repeat(20), 140, 16)).toBe(2);
    expect(estimateCommentLines('w'.repeat(20), 160, 16)).toBe(1);
  });

  it('改行はそこで行を分ける', () => {
    expect(estimateCommentLines('a\nb\nc', 200, 16)).toBe(3);
  });

  it('幅が分からなければ 1 行とみなす', () => {
    expect(estimateCommentLines('あ'.repeat(100), undefined, 16)).toBe(1);
  });
});
