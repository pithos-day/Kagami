import { useMemo } from 'react';
import { useChannels, useRecorded, useVideoDuration } from '../../api/epgstation/queries.ts';
import type { Tv } from '../../api/kagami/tvs.ts';
import { hasNoCm } from '../../lib/cmChannel.ts';
import type { Span } from '../../lib/cmDetect.ts';
import { cmTargetFile } from '../../lib/recordedCm.ts';
import { useQualities } from '../player/backend.ts';
import { useLiveCm, useRecordedCm } from '../player/cmMarks.ts';
import { fileStartAt, startedLate } from '../recorded/recordingStart.ts';

/**
 * TV が流しているものの CM の区間（放送時刻のミリ秒）。リモコンの再生バーと「CM をスキップ」に使う。
 * ライブは TV と同じ画質の CM の区間、録画は mp4 にエンコードして検出したものを、その mp4 を流しているときだけ。
 * NHK や、CM の区間がまだ分からないときは undefined
 */
export const useTvCm = (tv: Tv): readonly Span[] | undefined => {
  const recorded = tv.power ? tv.recorded : undefined;
  const channelId = tv.power && !recorded ? tv.channelId : undefined;
  const channels = useChannels();
  const fallback = useQualities().defaultName;
  const playback = tv.playback;
  const reportedQuality =
    playback && !playback.recordedId && playback.channelId === channelId
      ? playback.quality
      : undefined;
  const quality = reportedQuality ?? fallback;
  const live = useLiveCm(
    channelId !== undefined && quality !== undefined
      ? { channelId, quality, audio: 'main' }
      : undefined,
    hasNoCm(channels.data?.find((c) => c.id === channelId)),
  );

  const info = useRecorded(recorded?.id ?? 0, recorded !== undefined);
  const item = recorded ? info.data : undefined;
  const duration = useVideoDuration(recorded?.videoFileId);
  const fileStart =
    item && recorded
      ? fileStartAt(item, recorded.videoFileId, recorded.archive, duration.data)
      : undefined;
  const recordedCm = useRecordedCm({
    recordedId: recorded?.id ?? 0,
    targetFileId: recorded
      ? cmTargetFile(item?.videoFiles ?? undefined, recorded.archive?.encodedVideoFileId)?.id
      : undefined,
    playingFileId: recorded?.videoFileId,
    duration: duration.data,
    lateStart:
      item !== undefined && fileStart !== undefined && startedLate(item.startAt, fileStart),
    noCm: !recorded || hasNoCm(channels.data?.find((c) => c.id === item?.channelId)),
    awaitingFile: false,
  });
  const ranges = recordedCm.ranges;
  return useMemo(() => {
    if (!recorded) return live;
    if (fileStart === undefined || ranges.length === 0) return undefined;
    return ranges.map((r) => ({ from: fileStart + r.from * 1000, to: fileStart + r.to * 1000 }));
  }, [recorded, live, fileStart, ranges]);
};
