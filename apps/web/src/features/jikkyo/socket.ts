import { MINUTE_MS } from '../../lib/time.ts';
import { TIMESHIFT_SPAN_MS } from '../player/timeline.ts';
import { type CommentStyle, parseCommand } from './command.ts';

/**
 * NX-Jikkyo のコメントの受信。ニコニコ生放送互換のコメントサーバーに WebSocket でつなぐ。
 * 受信だけなら視聴セッションは要らない（スレッド ID を空にすると放送中のスレッドにつながる）
 */

const NX_JIKKYO_WS = 'wss://nx-jikkyo.tsukumijima.net/api/v1/channels';

export type JikkyoComment = {
  /** 重複を除くためのキー（スレッドとコメント番号） */
  key: string;
  /** 投稿された時刻（ミリ秒） */
  at: number;
  text: string;
  style: CommentStyle;
  /** スレッドの中のコメント番号（番号を足す前に保存した録画のコメントにはない） */
  no?: number;
  /** 投稿したユーザーの ID（commentList.ts の commentOrigin で見分ける。古い録画のコメントにはない） */
  userId?: string;
  /** ニコニコのプレミアム会員か */
  premium?: boolean;
};

type ChatMessage = {
  chat?: {
    thread?: string | number;
    no?: number;
    date?: number;
    date_usec?: number;
    mail?: string;
    content?: string;
    deleted?: number;
    user_id?: string;
    // WebSocket では 1 のように数で届き、一般会員なら項目ごとない
    premium?: number | boolean;
  };
};

/** コメントサーバーからのメッセージのうち、コメントだけを読む */
export const parseChat = (data: string): JikkyoComment | undefined => {
  let message: ChatMessage;
  try {
    message = JSON.parse(data) as ChatMessage;
  } catch {
    return undefined;
  }
  const chat = message.chat;
  if (!chat?.content || chat.deleted || chat.date === undefined || chat.no === undefined) {
    return undefined;
  }
  return {
    key: `${chat.thread}:${chat.no}`,
    at: chat.date * 1000 + Math.floor((chat.date_usec ?? 0) / 1000),
    text: chat.content,
    style: parseCommand(chat.mail),
    no: chat.no,
    userId: chat.user_id || undefined,
    premium: chat.premium === true || chat.premium === 1,
  };
};

const MAX_RETRY_MS = MINUTE_MS;

/**
 * comments にコメントを時刻順に足す関数を作る。同じコメント（スレッドとコメント番号が同じ）は 1 度だけ入れる。
 * WebSocket で受け取ったものと、server から取った見始める前のものを同じ配列にまとめるのに使う
 */
export const commentAdder = (comments: JikkyoComment[]) => {
  const seen = new Set(comments.map((c) => c.key));
  return (comment: JikkyoComment) => {
    if (seen.has(comment.key)) return;
    seen.add(comment.key);
    // ほとんどは新しい順に届くので、後ろから入れる場所を探す
    let i = comments.length;
    while (i > 0 && comments[i - 1].at > comment.at) i--;
    comments.splice(i, 0, comment);
    // 受信したコメントは、ライブで巻き戻して見られる長さだけ残す
    const cutoff = Date.now() - TIMESHIFT_SPAN_MS;
    while (comments.length > 0 && comments[0].at < cutoff) {
      const old = comments.shift();
      if (old) seen.delete(old.key);
    }
  };
};

/**
 * コメントを受信し続ける。切れたら間隔を空けてつなぎ直す（日付が変わるとスレッドも替わる）。
 * 受信したコメントは add に渡す。戻り値で接続を閉じる
 */
export const connectJikkyo = (jikkyoId: string, add: (comment: JikkyoComment) => void) => {
  let socket: WebSocket | undefined;
  let retry: ReturnType<typeof setTimeout> | undefined;
  let failures = 0;
  let closed = false;

  const open = () => {
    socket = new WebSocket(`${NX_JIKKYO_WS}/${encodeURIComponent(jikkyoId)}/ws/comment`);
    socket.addEventListener('open', () => {
      failures = 0;
      socket?.send(
        JSON.stringify([
          { ping: { content: 'rs:0' } },
          { ping: { content: 'ps:0' } },
          { thread: { version: '20061206', thread: '', user_id: '', res_from: -100 } },
          { ping: { content: 'pf:0' } },
          { ping: { content: 'rf:0' } },
        ]),
      );
    });
    socket.addEventListener('message', (e) => {
      if (typeof e.data !== 'string') return;
      const comment = parseChat(e.data);
      if (comment) add(comment);
    });
    socket.addEventListener('close', () => {
      if (closed) return;
      const wait = Math.min(MAX_RETRY_MS, 3000 * 2 ** failures);
      failures++;
      retry = setTimeout(open, wait);
    });
  };

  open();
  return () => {
    closed = true;
    clearTimeout(retry);
    socket?.close();
  };
};
