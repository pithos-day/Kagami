import { useEffect, useState } from 'react';
import { startSession } from './backend.ts';
import type { PlaybackSource } from './session.ts';

type State =
  | { status: 'starting' }
  | { status: 'ready'; playlistUrl: string; startPosition: number }
  | { status: 'error'; error: Error };

const toError = (error: unknown) => (error instanceof Error ? error : new Error(String(error)));

/**
 * source と quality に対応するセッションを開始し、変わるか画面を離れたら止める。
 * source はオブジェクトなので、呼び出し側で key を文字列にして渡す。
 */
export const usePlaybackSession = (
  source: PlaybackSource,
  sourceKey: string,
  quality: string,
): State => {
  const [state, setState] = useState<State>({ status: 'starting' });

  // biome-ignore lint/correctness/useExhaustiveDependencies: source は sourceKey で比較する
  useEffect(() => {
    const controller = new AbortController();
    let stop: (() => Promise<void>) | undefined;
    setState({ status: 'starting' });

    startSession({
      source,
      quality,
      signal: controller.signal,
      onFailure: (error) => {
        if (!controller.signal.aborted) setState({ status: 'error', error });
      },
    }).then(
      (session) => {
        if (controller.signal.aborted) {
          void session.stop();
          return;
        }
        stop = session.stop;
        setState({
          status: 'ready',
          playlistUrl: session.playlistUrl,
          startPosition: session.startPosition,
        });
      },
      (error: unknown) => {
        if (!controller.signal.aborted) setState({ status: 'error', error: toError(error) });
      },
    );

    return () => {
      controller.abort();
      void stop?.();
    };
  }, [sourceKey, quality]);

  return state;
};
