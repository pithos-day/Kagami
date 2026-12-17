import { cn } from 'cn';
import { Star } from 'lucide-react';
import { Link } from 'react-router';
import { type Clip, clipThumbnailUrl } from '../../api/kagami/clips.ts';
import { PersonLabel } from '../../components/PersonLabel.tsx';
import { t } from '../../i18n/index.ts';
import { formatClockDuration } from '../../lib/format.ts';
import { formatDate, formatTime } from '../../lib/time.ts';
import { ChannelLabel } from '../channels/ChannelLabel.tsx';

/** クリップの長さ（秒）。できる前は選んだ区間から出す */
const clipLength = (clip: Clip) => clip.duration ?? (clip.endAt - clip.startAt) / 1000;

export const formatClipCreatedAt = (clip: Clip) =>
  `${formatDate(clip.createdAt)} ${formatTime(clip.createdAt)}`;

/** クリップの状態のバッジ（できあがったものには出さない） */
export const ClipStateBadge = ({ clip }: { clip: Clip }) => {
  if (clip.state === 'encoding') return <span className="badge">{t('clip.state.encoding')}</span>;
  if (clip.state === 'failed') {
    return (
      <span className="badge badge-danger" title={clip.error}>
        {t('clip.state.failed')}
      </span>
    );
  }
  return null;
};

/** クリップの一覧の 1 件。サムネイル・長さ・タイトル・チャンネルと番組・作った人と日時 */
export const ClipCard = ({ clip }: { clip: Clip }) => (
  <Link to={`/clips/${clip.id}`} className="recorded-card">
    <div className="thumbnail">
      {clip.state === 'ready' && <img src={clipThumbnailUrl(clip.id)} alt="" loading="lazy" />}
      <div className="thumbnail-badges">
        <ClipStateBadge clip={clip} />
      </div>
      <span className="absolute right-1.5 bottom-1.5 rounded bg-black/75 px-1.5 py-0.5 text-white text-xs tabular-nums">
        {formatClockDuration(clipLength(clip))}
      </span>
    </div>
    <p className="recorded-card-title">{clip.title}</p>
    <div className="list-meta">
      <ChannelLabel channelId={clip.channelId} />
      {clip.programName && clip.programName !== clip.title && (
        <p className="truncate">{clip.programName}</p>
      )}
    </div>
    <p className="list-meta flex flex-wrap items-center gap-x-3 gap-y-1">
      <PersonLabel userId={clip.owner} />
      <span>{formatClipCreatedAt(clip)}</span>
      <span className="inline-flex items-center gap-0.5">
        <Star
          className={cn('size-3.5', clip.favorite && 'fill-amber-400 text-amber-400')}
          aria-label={t('recorded.favorites')}
        />
        {clip.favorites}
      </span>
    </p>
  </Link>
);
