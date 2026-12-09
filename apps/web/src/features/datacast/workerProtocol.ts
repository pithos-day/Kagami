import type { ResponseMessage } from 'web-bml/protocol';

/** 画面からワーカーへ */
export type WorkerRequest = { type: 'start'; url: string } | { type: 'stop' };

/** ワーカーから画面へ */
export type WorkerResponse =
  /** BML ブラウザに渡すメッセージ */
  | { type: 'bml'; message: ResponseMessage }
  /** ストリームにつながった（つなぎ直したときも送る） */
  | { type: 'connected' }
  /** ストリームが切れた。少し待ってつなぎ直す */
  | { type: 'error'; error: string }
  /** このセッションではデータ放送を受け取れない（録画の再生・セッションの終了） */
  | { type: 'unavailable'; error: string };
