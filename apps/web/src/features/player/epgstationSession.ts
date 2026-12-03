import { epg, type StreamConfig } from '../../api/epgstation/client.ts';
import {
  type PlaybackSession,
  type PlaybackSource,
  type StartSession,
  sleep,
  stopOnPageHide,
} from './session.ts';

/** EPGStation は keep が途切れたストリームを止めるので、公式の画面と同じ間隔で送る */
const KEEP_INTERVAL_MS = 10 * 1000;
const READY_POLL_MS = 1000;
const READY_TIMEOUT_MS = 60 * 1000;

/** 画質の名前を EPGStation の設定の mode（並び順）に読み替える。見つからなければ先頭 */
const modeOf = async (source: PlaybackSource, quality: string): Promise<number> => {
  const { data } = await epg.GET('/config');
  const stream = data?.streamConfig as StreamConfig | undefined;
  const names =
    source.kind === 'live'
      ? (stream?.live?.ts?.hls ?? stream?.live?.hls)
      : stream?.recorded?.ts?.hls;
  return Math.max(0, names?.indexOf(quality) ?? 0);
};

const startStream = async (source: PlaybackSource, mode: number): Promise<number> => {
  const result =
    source.kind === 'live'
      ? await epg.GET('/streams/live/{channelId}/hls', {
          params: { path: { channelId: source.channelId }, query: { mode } },
        })
      : await epg.GET('/streams/recorded/{videoFileId}/hls', {
          params: {
            path: { videoFileId: source.videoFileId },
            query: { mode, ss: Math.floor(source.position) },
          },
        });
  if (!result.data) throw new Error(`ストリームを開始できません（${result.response.status}）`);
  return result.data.streamId;
};

const stopStream = (streamId: number) =>
  epg.DELETE('/streams/{streamId}', { params: { path: { streamId } } });

/** ffmpeg が最初のセグメントを書き出して、プレイリストが読めるようになるまで待つ */
const waitUntilReady = async (streamId: number, signal: AbortSignal) => {
  const deadline = Date.now() + READY_TIMEOUT_MS;
  while (Date.now() < deadline) {
    // 準備中に画面を離れたりチャンネルを変えたりしたら、待たずに止める
    signal.throwIfAborted();
    const { data } = await epg.GET('/streams', { params: { query: { isHalfWidth: true } } });
    const item = data?.items.find((i) => i.streamId === streamId);
    if (item === undefined) throw new Error('ストリームが停止しました');
    if (item.isEnable) return;
    await sleep(READY_POLL_MS, signal);
  }
  throw new Error('ストリームの準備がタイムアウトしました');
};

export const startEpgStationSession: StartSession = async ({ source, quality, signal }) => {
  const streamId = await startStream(source, await modeOf(source, quality));
  const keepTimer = setInterval(() => {
    void epg.PUT('/streams/{streamId}/keep', { params: { path: { streamId } } });
  }, KEEP_INTERVAL_MS);

  const removePageHide = stopOnPageHide(`/api/epg/streams/${streamId}`);

  const session: PlaybackSession = {
    playlistUrl: `/streamfiles/stream${streamId}.m3u8`,
    stop: async () => {
      clearInterval(keepTimer);
      removePageHide();
      await stopStream(streamId);
    },
  };

  try {
    await waitUntilReady(streamId, signal);
  } catch (error) {
    await session.stop();
    throw error;
  }
  return session;
};
