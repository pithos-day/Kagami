import { cn } from 'cn';
import { Link as LinkIcon, Pencil, Star } from 'lucide-react';
import { type FormEvent, useRef, useState } from 'react';
import { Link, useNavigate, useParams } from 'react-router';
import {
  type Clip,
  clipVideoUrl,
  useClip,
  useRenameClip,
  useSetClipFavorite,
  useTrashClip,
} from '../../api/kagami/clips.ts';
import { PersonLabel } from '../../components/PersonLabel.tsx';
import { Button } from '../../components/ui/button.tsx';
import { t } from '../../i18n/index.ts';
import { copyText } from '../../lib/clipboard.ts';
import { validClipTitle } from '../../lib/clipRange.ts';
import { formatBytes } from '../../lib/format.ts';
import { formatRange } from '../../lib/time.ts';
import { useElementHeight } from '../../lib/useElementHeight.ts';
import { useCurrentUser } from '../auth/currentUser.ts';
import { ChannelLabel } from '../channels/ChannelLabel.tsx';
import { CommentLayer } from '../jikkyo/CommentLayer.tsx';
import { CommentList } from '../jikkyo/CommentList.tsx';
import { commentsControl } from '../jikkyo/commentsControl.ts';
import { useClipComments } from '../jikkyo/recordedComments.ts';
import { useCommentsSetting } from '../jikkyo/useCommentsSetting.ts';
import { type PlaybackHandle, SetPlaybackHandle } from '../player/playbackHandle.tsx';
import { VideoFilePlayer } from '../player/VideoFilePlayer.tsx';
import { ClipStateBadge, formatClipCreatedAt } from './ClipCard.tsx';
import type { TrashedClipState } from './ClipsPage.tsx';

/** クリップのページ。作っている途中ならできるまで待ち、できたら実況コメントと一緒に再生する */
export const ClipPage = () => {
  const id = useParams().clipId ?? '';
  const clip = useClip(id);
  if (clip.isPending) return <p className="page muted">{t('common.loading')}</p>;
  if (clip.isError || !clip.data) return <p className="page error">{t('clip.notFound')}</p>;
  return <ClipView clip={clip.data} />;
};

const ClipView = ({ clip }: { clip: Clip }) => {
  const user = useCurrentUser();
  const navigate = useNavigate();
  const trash = useTrashClip();
  const playbackRef = useRef<PlaybackHandle | undefined>(undefined);
  const [playerBoxRef, playerHeight] = useElementHeight();
  // 名前を変えたり消したりできるのは、作った人と管理者だけ（server でも断る）
  const canManage = user.role === 'admin' || user.id === clip.owner;

  return (
    <article className="recorded-detail mx-auto grid max-w-[96rem] gap-6 p-4 max-lg:gap-4 lg:grid-cols-[minmax(0,1fr)_29rem]">
      <div className="flex min-w-0 flex-col gap-4 max-lg:contents">
        <div ref={playerBoxRef} className="max-lg:order-1">
          {clip.state === 'ready' ? (
            <ClipPlayer clip={clip} playback={playbackRef} />
          ) : (
            <div className="player player-placeholder muted">
              {clip.state === 'encoding'
                ? t('clip.encoding.note')
                : t('clip.failed.note', { error: clip.error ?? '' })}
            </div>
          )}
        </div>
        <header className="max-lg:order-2">
          <p className="list-meta flex flex-wrap items-center gap-x-3 gap-y-1">
            <ChannelLabel channelId={clip.channelId} />
            <span>{formatRange(clip.startAt, clip.endAt)}</span>
            {clip.size !== undefined && <span>{formatBytes(clip.size)}</span>}
            <ClipStateBadge clip={clip} />
          </p>
          <ClipTitle clip={clip} canManage={canManage} />
          {clip.programName && clip.programName !== clip.title && (
            <p className="list-meta">{clip.programName}</p>
          )}
          <div className="mt-2 flex flex-wrap items-center gap-x-4 gap-y-2">
            <ClipFavoriteButton clip={clip} />
            <span className="list-meta inline-flex items-center gap-1.5">
              {t('clip.createdBy')}
              <PersonLabel userId={clip.owner} />
              {formatClipCreatedAt(clip)}
            </span>
            {clip.recordedId !== undefined && (
              <Link className="list-meta" to={`/recorded/${clip.recordedId}`}>
                {t('clip.recorded')}
              </Link>
            )}
          </div>
        </header>
        <div className="flex min-w-0 flex-col gap-2 max-lg:order-4">
          {trash.error && <p className="error">{trash.error.message}</p>}
          <div className="list-actions">
            <CopyLinkButton />
            {clip.state === 'ready' && (
              <a className="button" href={clipVideoUrl(clip.id)} download={`${clip.title}.mp4`}>
                {t('clip.download')}
              </a>
            )}
            {canManage && (
              <button
                type="button"
                className="danger"
                // 作っている途中は消せない（server も断る）
                disabled={trash.isPending || clip.state === 'encoding'}
                onClick={() =>
                  // ゴミ箱から戻せるので確認は出さない。消したクリップのページに戻れないよう、履歴を置き換えて一覧へ
                  trash.mutate(clip.id, {
                    onSuccess: () =>
                      navigate('/recorded/clips', {
                        replace: true,
                        state: {
                          trashedClip: { id: clip.id, title: clip.title },
                        } satisfies TrashedClipState,
                      }),
                  })
                }
              >
                {t('common.delete')}
              </button>
            )}
          </div>
        </div>
      </div>
      {clip.state === 'ready' && (
        <ClipCommentList clip={clip} playback={playbackRef} height={playerHeight || undefined} />
      )}
    </article>
  );
};

/** クリップの再生。保存した実況コメントを重ねる（操作部のボタンで消せる） */
const ClipPlayer = ({
  clip,
  playback,
}: {
  clip: Clip;
  playback: React.RefObject<PlaybackHandle | undefined>;
}) => {
  const saved = useClipComments(clip.id);
  const [enabled, setEnabled] = useCommentsSetting();
  return (
    <VideoFilePlayer
      src={clipVideoUrl(clip.id)}
      broadcastStart={clip.startAt}
      info={{ title: clip.title }}
      comments={commentsControl(enabled, setEnabled, saved)}
      overlay={({ video }) => (
        <>
          {enabled && saved.available && (
            <CommentLayer
              video={video}
              comments={saved.comments}
              wallTime={() => clip.startAt + video.currentTime * 1000}
            />
          )}
          <SetPlaybackHandle
            handle={playback}
            value={{
              wallTime: () => clip.startAt + video.currentTime * 1000,
              seek: (wall) => {
                video.currentTime = Math.max(0, (wall - clip.startAt) / 1000);
              },
            }}
          />
        </>
      )}
    />
  );
};

const ClipCommentList = ({
  clip,
  playback,
  height,
}: {
  clip: Clip;
  playback: React.RefObject<PlaybackHandle | undefined>;
  height: number | undefined;
}) => {
  const saved = useClipComments(clip.id);
  if (!saved.available) return null;
  return (
    <div className="min-w-0 max-lg:order-3 lg:self-start">
      <CommentList
        feed={{ comments: saved.comments, loading: false }}
        programStart={clip.startAt}
        handle={playback}
        height={height}
      />
    </div>
  );
};

/** タイトル。作った人と管理者は変えられる */
const ClipTitle = ({ clip, canManage }: { clip: Clip; canManage: boolean }) => {
  const rename = useRenameClip();
  const [editing, setEditing] = useState<string>();
  if (editing === undefined) {
    return (
      <div className="flex items-start gap-1">
        <h1 className="min-w-0">{clip.title}</h1>
        {canManage && (
          <Button
            variant="ghost"
            size="icon"
            className="shrink-0 text-muted-foreground"
            aria-label={t('clip.rename')}
            title={t('clip.rename')}
            onClick={() => setEditing(clip.title)}
          >
            <Pencil />
          </Button>
        )}
      </div>
    );
  }
  const valid = validClipTitle(editing);
  const submit = (e: FormEvent) => {
    e.preventDefault();
    if (!valid) return;
    rename.mutate(
      { id: clip.id, title: editing.trim() },
      { onSuccess: () => setEditing(undefined) },
    );
  };
  return (
    <form onSubmit={submit} className="flex flex-col gap-2">
      <div className="flex flex-wrap gap-2">
        <input
          className="min-w-0 flex-1"
          value={editing}
          onChange={(e) => setEditing(e.target.value)}
          aria-label={t('clip.editor.titleLabel')}
          // biome-ignore lint/a11y/noAutofocus: 押したボタンの代わりに出す入力欄なので、そのまま入力できるようにする
          autoFocus
        />
        <button type="submit" className="primary" disabled={!valid || rename.isPending}>
          {t('clip.rename.submit')}
        </button>
        <button type="button" onClick={() => setEditing(undefined)}>
          {t('common.cancel')}
        </button>
      </div>
      {!valid && <p className="error">{t('clip.problem.title')}</p>}
      {rename.error && <p className="error">{rename.error.message}</p>}
    </form>
  );
};

const ClipFavoriteButton = ({ clip }: { clip: Clip }) => {
  const setFavorite = useSetClipFavorite();
  const label = t(clip.favorite ? 'clip.favorite.remove' : 'clip.favorite.add');
  return (
    <Button
      variant="outline"
      size="sm"
      aria-pressed={clip.favorite}
      aria-label={label}
      title={label}
      className="rounded-full"
      onClick={() => setFavorite.mutate({ id: clip.id, on: !clip.favorite })}
    >
      <Star className={cn(clip.favorite && 'fill-amber-400 text-amber-400')} />
      <span className="tabular-nums">{clip.favorites}</span>
    </Button>
  );
};

/** このページのリンクをコピーする。コピーできたかをボタンの横に出す */
const CopyLinkButton = () => {
  const [result, setResult] = useState<'copied' | 'failed'>();
  const copy = () => {
    copyText(window.location.href)
      .then(() => setResult('copied'))
      .catch(() => setResult('failed'));
  };
  return (
    <>
      <button type="button" onClick={copy} className="inline-flex items-center gap-1.5">
        <LinkIcon className="size-4" aria-hidden />
        {t('clip.copyLink')}
      </button>
      {result && (
        <span className={result === 'failed' ? 'error' : 'list-meta'} role="status">
          {t(result === 'copied' ? 'clip.copied' : 'clip.copyFailed')}
        </span>
      )}
    </>
  );
};
