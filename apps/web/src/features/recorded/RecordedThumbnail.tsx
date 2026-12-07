import { cn } from 'cn';
import { useVideoDuration } from '../../api/epgstation/queries.ts';
import { thumbnailUrl } from '../../api/epgstation/urls.ts';
import { useRecordedMeta } from '../../api/kagami/recorded.ts';
import { useThumbnailCandidates } from '../../api/kagami/thumbnailCandidates.ts';
import { t } from '../../i18n/index.ts';
import { formatClockDuration } from '../../lib/format.ts';
import {
  patternLetter,
  patternScene,
  sceneImageUrl,
  type ThumbnailPattern,
} from './thumbnailPattern.ts';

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
 * pattern（試験的な機能）を渡すと、その選び方で server が選んだ場面を出し、左上に選び方の文字を添える
 */
export const RecordedThumbnail = ({
  item,
  className,
  pattern,
}: {
  item: Item;
  className?: string;
  pattern?: ThumbnailPattern;
}) => {
  const thumbnail = item.thumbnails?.[0];
  const file = item.videoFiles?.find((f) => f.type === 'ts') ?? item.videoFiles?.[0];
  const candidates = useThumbnailCandidates(
    item.id,
    file?.id,
    pattern !== undefined && pattern !== 'current',
  );
  const scene = pattern && patternScene(pattern, candidates.data, candidates.isError);
  // 録画中は長さが伸びていくので出さない
  const duration = useVideoDuration(item.isRecording ? undefined : file?.id);
  const meta = useRecordedMeta();
  const watched = meta.data?.progress[item.id];
  const ratio =
    watched !== undefined && duration.data ? Math.min(1, watched / duration.data) : undefined;

  return (
    <div className={cn('thumbnail', className)}>
      {scene?.kind === 'image' && file ? (
        <img src={sceneImageUrl(file.id, scene.candidate.position)} alt="" loading="lazy" />
      ) : (
        thumbnail !== undefined && <img src={thumbnailUrl(thumbnail)} alt="" loading="lazy" />
      )}
      <div className="thumbnail-badges">
        {pattern && scene && (
          <span
            className="badge"
            title={
              scene.kind === 'image'
                ? t(
                    scene.candidate.score === undefined
                      ? 'recorded.thumbnailPattern.at'
                      : 'recorded.thumbnailPattern.score',
                    {
                      letter: patternLetter(pattern),
                      time: formatClockDuration(scene.candidate.position),
                      score: scene.candidate.score ?? '',
                    },
                  )
                : undefined
            }
          >
            {patternLetter(pattern)}
            {scene.kind === 'fallback' && ` ${t(`recorded.thumbnailPattern.${scene.reason}`)}`}
          </span>
        )}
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
