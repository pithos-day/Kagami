import { useEffect, useState } from 'react';
import { startEpgStationSession } from './epgstationSession.ts';
import type { PlaybackSource } from './session.ts';

type State =
  | { status: 'starting' }
  | { status: 'ready'; playlistUrl: string }
  | { status: 'error'; error: Error };

/**
 * source と mode に対応するセッションを開始し、変わるか画面を離れたら止める。
 * source はオブジェクトなので、呼び出し側で key を文字列にして渡す。
 */
export const usePlaybackSession = (
  source: PlaybackSource | undefined,
  sourceKey: string,
  mode: number,
): State => {
  const [state, setState] = useState<State>({ status: 'starting' });

  // biome-ignore lint/correctness/useExhaustiveDependencies: source は sourceKey で比較する
  useEffect(() => {
    if (source === undefined) return;
    const controller = new AbortController();
    let stop: (() => Promise<void>) | undefined;
    setState({ status: 'starting' });

    startEpgStationSession(source, mode, controller.signal).then(
      (session) => {
        if (controller.signal.aborted) {
          void session.stop();
          return;
        }
        stop = session.stop;
        setState({ status: 'ready', playlistUrl: session.playlistUrl });
      },
      (error: unknown) => {
        if (controller.signal.aborted) return;
        setState({
          status: 'error',
          error: error instanceof Error ? error : new Error(String(error)),
        });
      },
    );

    return () => {
      controller.abort();
      void stop?.();
    };
  }, [sourceKey, mode]);

  return state;
};
