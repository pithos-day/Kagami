import { describe, expect, it } from 'vitest';
import { parseChat } from './socket.ts';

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
    });
  });

  it('コメント以外のメッセージや壊れたデータは無視する', () => {
    expect(parseChat('{"ping":{"content":"rf:0"}}')).toBeUndefined();
    expect(parseChat('{"thread":{"resultcode":0}}')).toBeUndefined();
    expect(parseChat('{"chat":{"no":1,"date":1,"content":""}}')).toBeUndefined();
    expect(parseChat('not json')).toBeUndefined();
  });
});
