import { describe, expect, it } from 'vitest';
import { commentAdder, parseChat } from './socket.ts';

describe('parseChat', () => {
  it('コメントを読む', () => {
    const data = JSON.stringify({
      chat: {
        thread: '29195',
        no: 3460,
        date: 1796342902,
        date_usec: 173276,
        mail: '184 ue',
        content: 'ドクロで飲まないと',
      },
    });
    expect(parseChat(data)).toEqual({
      key: '29195:3460',
      at: 1796342902173,
      text: 'ドクロで飲まないと',
      style: { color: '#ffffff', position: 'ue', size: 'medium' },
      no: 3460,
      userId: undefined,
      premium: false,
    });
  });

  it('ユーザー ID とプレミアム会員か（WebSocket では 1 で届く）を読む', () => {
    const data = JSON.stringify({
      chat: {
        thread: '29297',
        no: 34810,
        date: 1796656720,
        user_id: 'nicolive:a:V-0vPli7X1mwa9lZ',
        premium: 1,
        anonymity: 1,
        content: '当時金ってそんな価値なかったろ',
      },
    });
    expect(parseChat(data)).toMatchObject({ userId: 'nicolive:a:V-0vPli7X1mwa9lZ', premium: true });
  });

  it('コメント以外のメッセージや壊れたデータは無視する', () => {
    expect(parseChat('{"ping":{"content":"rf:0"}}')).toBeUndefined();
    expect(parseChat('{"thread":{"resultcode":0}}')).toBeUndefined();
    expect(parseChat('{"chat":{"no":1,"date":1,"content":""}}')).toBeUndefined();
    expect(parseChat('not json')).toBeUndefined();
  });
});

describe('commentAdder', () => {
  const now = Date.now();
  const comment = (key: string, at: number) => ({
    key,
    at,
    text: key,
    style: { color: '#ffffff', position: 'naka', size: 'medium' } as const,
  });

  it('時刻順に入れ、同じコメントは 1 度だけにする', () => {
    const comments = [comment('1:5', now - 1000)];
    const add = commentAdder(comments);
    add(comment('1:1', now - 5000));
    add(comment('1:3', now - 3000));
    add(comment('1:5', now - 1000));
    expect(comments.map((c) => c.key)).toEqual(['1:1', '1:3', '1:5']);
  });
});
