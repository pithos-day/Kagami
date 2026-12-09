/// <reference lib="webworker" />
/**
 * データ放送のパケットを transcoder から受け取り、web-bml の decodeTS で BML ブラウザに渡すメッセージにする。
 * 地上波で 1〜2 Mbps あり、分解はそれなりに重いので、画面とは別のスレッドで動かす。
 *
 * 変換が差し替わる（録画中のファイルからライブの変換に切り替わるなど）とストリームが終わるので、つなぎ直す。
 * つなぎ直すたびに decodeTS を作り直す（途中から読んだ TS を前の続きとして扱わない）
 */
import { decodeTS } from 'web-bml/ts';
import type { WorkerRequest, WorkerResponse } from './workerProtocol.ts';

declare const self: DedicatedWorkerGlobalScope;

/** つなぎ直すまで待つ時間 */
const RETRY_MS = 2000;

let controller: AbortController | undefined;

const post = (message: WorkerResponse) => self.postMessage(message);

const sleep = (ms: number, signal: AbortSignal) =>
  new Promise<void>((resolve) => {
    const id = setTimeout(resolve, ms);
    signal.addEventListener('abort', () => {
      clearTimeout(id);
      resolve();
    });
  });

const stream = async (url: string, signal: AbortSignal) => {
  while (!signal.aborted) {
    try {
      const response = await fetch(url, { signal, cache: 'no-store' });
      if (response.status === 404) {
        // セッションが終わったか、録画を再生している。つなぎ直しても変わらない
        const body = (await response.json().catch(() => ({}))) as { error?: string };
        post({ type: 'unavailable', error: body.error ?? `datacast: ${response.status}` });
        return;
      }
      if (!response.ok || !response.body) throw new Error(`datacast: ${response.status}`);
      post({ type: 'connected' });
      const reader = decodeTS({ sendCallback: (message) => post({ type: 'bml', message }) });
      const body = response.body.getReader();
      for (;;) {
        const { done, value } = await body.read();
        if (done) break;
        reader.push(value);
      }
    } catch (error) {
      if (signal.aborted) return;
      post({ type: 'error', error: error instanceof Error ? error.message : String(error) });
    }
    await sleep(RETRY_MS, signal);
  }
};

self.onmessage = (event: MessageEvent<WorkerRequest>) => {
  controller?.abort();
  controller = undefined;
  if (event.data.type === 'start') {
    controller = new AbortController();
    void stream(event.data.url, controller.signal);
  }
};
