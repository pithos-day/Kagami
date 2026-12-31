import type { Tv } from '../../api/kagami/tvs.ts';
import { tvAudio, tvQuality } from '../../lib/tvRemote.ts';
import { useQualities } from '../player/backend.ts';
import type { AudioTrack } from '../player/session.ts';

/** TV が変換して流す画質（value）と、選べる画質。画質の一覧がまだ取れていなければ value は undefined */
export const useTvQuality = (tv: Tv) => {
  const { names, defaultName } = useQualities();
  return { names, defaultName, value: tvQuality(tv.settings.quality, names, defaultName) };
};

/**
 * TV が channelId のライブを流している画質と音声。手元の映像と CM の区間で、TV と同じ変換を見るのに使う。
 * TV がまだ知らせていなければ、TV がこれから開くもの（TV の設定）にする
 */
export const useTvLiveStream = (
  tv: Tv,
  channelId: number | undefined,
): { quality: string | undefined; audio: AudioTrack } => {
  const fallback = useTvQuality(tv).value;
  const playback =
    tv.playback && !tv.playback.recordedId && tv.playback.channelId === channelId
      ? tv.playback
      : undefined;
  return {
    quality: playback?.quality ?? fallback,
    audio: playback?.audio ?? tvAudio(tv.settings),
  };
};
