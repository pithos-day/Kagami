/** SSE が切れてブラウザがつなぎ直すのをやめたとき（server の再起動中に 502 が返ったなど）に、つなぎ直すまでの時間 */
const REOPEN_MS = 5000;

type Listener = {
  onData: (data: string) => void;
  onOpenChange?: (open: boolean) => void;
};

type Stream = {
  source?: EventSource;
  timer?: ReturnType<typeof setTimeout>;
  open: boolean;
  listeners: Set<Listener>;
};

/**
 * server からの SSE を受ける。同じ URL は 1 本だけつなぎ、使う画面が全部閉じたら切る。
 * server はつながるたびに最初に全体を送るので、つなぎ直したら最新の状態に戻る
 */
const streams = new Map<string, Stream>();

const setOpen = (stream: Stream, open: boolean) => {
  if (stream.open === open) return;
  stream.open = open;
  for (const listener of stream.listeners) listener.onOpenChange?.(open);
};

const connect = (url: string, stream: Stream) => {
  const source = new EventSource(url);
  stream.source = source;
  source.onopen = () => setOpen(stream, true);
  source.onmessage = (event: MessageEvent<string>) => {
    for (const listener of stream.listeners) listener.onData(event.data);
  };
  source.onerror = () => {
    // ブラウザがつなぎ直している間（CONNECTING）も、つながっていないとみなす
    setOpen(stream, false);
    if (source.readyState !== EventSource.CLOSED) return;
    source.close();
    stream.timer = setTimeout(() => {
      if (streams.get(url) === stream) connect(url, stream);
    }, REOPEN_MS);
  };
};

/**
 * ページを離れるときは SSE を閉じ、ブラウザの「戻る」でそのまま戻ってきたらつなぎ直す。
 * 閉じないと、ブラウザが離れたページを取っておく間（bfcache）つながったままになり、
 * 再読み込みを繰り返すと HTTP/1.1 の同じサイトへの接続の上限（6 本）を使い切って、何も読み込めなくなる
 */
if (typeof window !== 'undefined') {
  window.addEventListener('pagehide', () => {
    for (const stream of streams.values()) {
      clearTimeout(stream.timer);
      stream.source?.close();
      setOpen(stream, false);
    }
  });
  window.addEventListener('pageshow', (event) => {
    if (!event.persisted) return;
    for (const [url, stream] of streams) connect(url, stream);
  });
}

/**
 * url の SSE を受け、届くたびに onData を呼ぶ。onOpenChange はつながった・切れたときに呼ぶ
 * （切れている間は、呼び出し側が問い合わせで補う）。返した関数で受けるのをやめる
 */
export const subscribeEvents = <T>(
  url: string,
  onData: (data: T) => void,
  onOpenChange?: (open: boolean) => void,
) => {
  let stream = streams.get(url);
  if (!stream) {
    stream = { open: false, listeners: new Set() };
    streams.set(url, stream);
    connect(url, stream);
  }
  const listener: Listener = { onData: (data) => onData(JSON.parse(data) as T), onOpenChange };
  stream.listeners.add(listener);
  if (stream.open) onOpenChange?.(true);
  const current = stream;
  return () => {
    current.listeners.delete(listener);
    if (current.listeners.size > 0) return;
    clearTimeout(current.timer);
    current.source?.close();
    streams.delete(url);
  };
};
