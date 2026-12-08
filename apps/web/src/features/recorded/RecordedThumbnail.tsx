import { cn } from 'cn';
import { useVideoDuration } from '../../api/epgstation/queries.ts';
import { thumbnailUrl } from '../../api/epgstation/urls.ts';
import { useRecordedMeta } from '../../api/kagami/recorded.ts';
import { useThumbnailScene } from '../../api/kagami/thumbnailScene.ts';
import { t } from '../../i18n/index.ts';
import { formatClockDuration } from '../../lib/format.ts';
import { sceneImageUrl } from './thumbnailScene.ts';

type Item = {
  id: number;
  isRecording: boolean;
  isEncoding: boolean;
  isProtected: boolean;
  thumbnails?: number[];
  videoFiles?: { id: number; type: 'ts' | 'encoded' }[];
};

/**
 * 録画のサムネイル。YouTube のように右下に長さ、下端にどこまで見たかを出す。
 * 長さは録画ファイルの実際の長さなので、途中で止めた録画は止めたところまでの長さになる。
 * 画像は server が選んだ番組の場面（CM の場面を外す）。選べるまでは EPGStation のサムネイルを出す
 */
export const RecordedThumbnail = ({ item, className }: { item: Item; className?: string }) => {
  const thumbnail = item.thumbnails?.[0];
  const file = item.videoFiles?.find((f) => f.type === 'ts') ?? item.videoFiles?.[0];
  const scene = sceneImageUrl(useThumbnailScene(item.id).data);
  // 録画中は長さが伸びていくので出さない
  const duration = useVideoDuration(item.isRecording ? undefined : file?.id);
  const meta = useRecordedMeta();
  const watched = meta.data?.progress[item.id];
  const ratio =
    watched !== undefined && duration.data ? Math.min(1, watched / duration.data) : undefined;

  return (
    <div className={cn('thumbnail', className)}>
      {scene !== undefined ? (
        <img src={scene} alt="" loading="lazy" />
      ) : (
        thumbnail !== undefined && <img src={thumbnailUrl(thumbnail)} alt="" loading="lazy" />
      )}
      <div className="thumbnail-badges">
        {item.isRecording && (
          <span className="badge badge-danger">{t('recorded.badge.recording')}</span>
        )}
        {item.isEncoding && <span className="badge">{t('recorded.badge.encoding')}</span>}
        {item.isProtected && <span className="badge">{t('recorded.badge.protected')}</span>}
      </div>
      {duration.data !== undefined && (
        <span className="absolute right-1 bottom-1.5 rounded bg-black/80 px-1 text-xs leading-5 font-medium text-white tabular-nums">
          {formatClockDuration(duration.data)}
        </span>
      )}
      {ratio !== undefined && ratio > 0 && (
        <div className="absolute inset-x-0 bottom-0 h-1 bg-white/40">
          <div className="h-full bg-primary" style={{ width: `${ratio * 100}%` }} />
        </div>
      )}
    </div>
  );
};
