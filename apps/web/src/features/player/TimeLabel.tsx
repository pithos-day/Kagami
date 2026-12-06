import { cn } from 'cn';
import { t } from '../../i18n/index.ts';
import type { Media } from './HlsVideo.tsx';
import type { Timeline } from './PlayerControls.tsx';
import { liveWallTime, seekableEnd } from './seek.ts';
import {
  formatClock,
  formatProgramTime,
  isAtLiveEdge,
  isPlayingRecording,
  liveTimeLabel,
} from './timeline.ts';
import { useFragments } from './useFragments.ts';
import { useTick } from './useTick.ts';

export const TimeLabel = ({
  video,
  hls,
  timeline,
}: {
  video: HTMLVideoElement;
  hls: Media['hls'];
  timeline: Timeline;
}) => {
  useTick(video);
  const fragments = useFragments(hls);

  if (timeline.kind === 'live') {
    const at = liveWallTime(video, fragments, timeline);
    const edge = hls?.liveSyncPosition ?? seekableEnd(video);
    // 録画から再生しているときは、ライブに戻れるようにいつも押せるようにする
    const onLive = isPlayingRecording(timeline.recording) ? timeline.recording.onLive : undefined;
    const atEdge =
      !onLive && isAtLiveEdge({ wall: at, now: Date.now(), currentTime: video.currentTime, edge });
    return (
      <div className="ml-1 flex items-center gap-2 text-sm">
        <button
          type="button"
          className={cn(
            'flex items-center gap-1.5 rounded-full border-0 bg-transparent px-2 py-1 text-sm',
            atEdge ? 'text-white' : 'text-white/70 hover:bg-white/15',
          )}
          disabled={atEdge}
          onClick={() => {
            if (onLive) onLive();
            else video.currentTime = edge;
          }}
        >
          <span className={cn('size-2 rounded-full', atEdge ? 'bg-red-600' : 'bg-white/50')} />
          {atEdge ? t('player.live') : t('player.backToLive')}
        </button>
        {at !== undefined && !atEdge && (
          <span className="tabular-nums">
            {liveTimeLabel({
              wall: at,
              programStart: timeline.programStart,
              withName: false,
            }) ?? formatClock(at)}
          </span>
        )}
      </div>
    );
  }

  const offset = timeline.kind === 'recorded' ? timeline.offset : 0;
  // 番組の長さが分かればそれを、分からなければファイルの長さを出す
  const duration =
    timeline.program?.duration ??
    (timeline.kind === 'recorded' ? timeline.duration : video.duration);
  return (
    <span className="ml-2 text-sm tabular-nums">
      {formatProgramTime(offset + video.currentTime - (timeline.program?.start ?? 0))}
      {Number.isFinite(duration) && duration > 0 && ` / ${formatProgramTime(duration)}`}
    </span>
  );
};
