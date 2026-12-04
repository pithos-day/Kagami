import { useRecording, useRecordingFileStart } from '../../api/epgstation/queries.ts';

type RecordingItem = {
  channelId?: number;
  startAt: number;
  endAt: number;
  isRecording: boolean;
  videoFiles?: { id: number; type: string }[];
};

/** チャンネルでいま録画している TS のファイル。なければ undefined */
export const findLiveRecording = (
  records: readonly RecordingItem[],
  channelId: number,
  now: number,
): number | undefined => {
  const item = records.find(
    (r) => r.isRecording && r.channelId === channelId && r.startAt <= now && now < r.endAt,
  );
  return item?.videoFiles?.find((f) => f.type === 'ts')?.id;
};

/**
 * ライブ視聴中のチャンネルを録画していれば、そのファイルと先頭の放送時刻（ミリ秒）。
 * 録画は番組の途中から始まることがある（チューナーが空かなかったなど）ので、先頭の時刻は番組の開始時刻ではなく
 * ファイルの長さから見積もる
 */
export const useLiveRecording = (channelId: number | undefined) => {
  const recording = useRecording();
  const videoFileId =
    channelId !== undefined && recording.data
      ? findLiveRecording(recording.data, channelId, Date.now())
      : undefined;
  const from = useRecordingFileStart(videoFileId);
  return videoFileId !== undefined && from.data !== undefined
    ? { videoFileId, from: from.data }
    : undefined;
};
