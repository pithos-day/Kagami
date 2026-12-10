import { cn } from 'cn';
import { Folder as FolderIcon, LoaderCircle, Star, Tv as TvIcon } from 'lucide-react';
import { useEffect, useMemo, useRef, useState } from 'react';
import { Link, useNavigate, useParams } from 'react-router';
import {
  useChannels,
  useDeleteRecorded,
  useRecorded,
  useSetRecordedProtected,
  useVideoDuration,
} from '../../api/epgstation/queries.ts';
import { thumbnailUrl, videoDownloadUrl } from '../../api/epgstation/urls.ts';
import { useFolders, useSetRecordedFolder } from '../../api/kagami/folders.ts';
import {
  type RecordedArchive,
  useRecordedMeta,
  useRetryArchive,
  useSetFavorite,
} from '../../api/kagami/recorded.ts';
import { type Tv, useControlTv, useTvs } from '../../api/kagami/tvs.ts';
import { PersonLabel } from '../../components/PersonLabel.tsx';
import { Button } from '../../components/ui/button.tsx';
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuLabel,
  DropdownMenuTrigger,
} from '../../components/ui/dropdown-menu.tsx';
import { t } from '../../i18n/index.ts';
import { hasNoCm } from '../../lib/cmChannel.ts';
import { formatBytes, formatDuration } from '../../lib/format.ts';
import { cmTargetFile } from '../../lib/recordedCm.ts';
import { formatDate, formatRange, formatTime } from '../../lib/time.ts';
import { playOnTvUnavailableReason, recordedControl, tvStartPosition } from '../../lib/tvRemote.ts';
import { useElementHeight } from '../../lib/useElementHeight.ts';
import { usePageVisible } from '../../lib/usePageVisible.ts';
import { useIsAdmin } from '../auth/currentUser.ts';
import { CommentList } from '../jikkyo/CommentList.tsx';
import { useRecordedComments } from '../jikkyo/recordedComments.ts';
import { useRecordedCm } from '../player/cmMarks.ts';
import type { PlaybackHandle } from '../player/playbackHandle.tsx';
import { archiveGaveUp, type PendingArchive, pendingArchive } from './archive.ts';
import { RecordedPlayer } from './RecordedPlayer.tsx';
import { RelatedRecordings } from './RelatedRecordings.tsx';
import { fileStartAt, startedLate } from './recordingStart.ts';
import type { TrashedState } from './TrashedNotice.tsx';

export const RecordedDetailPage = () => {
  const recordedId = Number(useParams().recordedId);
  const navigate = useNavigate();
  const recorded = useRecorded(recordedId);
  const channels = useChannels();
  const setProtected = useSetRecordedProtected();
  const deleteRecorded = useDeleteRecorded();
  const isAdmin = useIsAdmin();
  // 保存用のエンコードが終わるか、あきらめるまで、記録を取り直して状態を出す
  const meta = useRecordedMeta((data) => {
    const state = pendingArchive(data.archives[recordedId], { isRecording: false })?.state;
    return state === 'encoding' || state === 'waiting';
  });
  const owner = meta.data?.owners[recordedId];
  const archive = meta.data?.archives[recordedId];
  const [playingFileId, setPlayingFileId] = useState<number>();
  const savedComments = useRecordedComments(recordedId);
  // コメントリストから再生位置を読んだり、押した時間へ動いたりするためのもの
  const playbackRef = useRef<PlaybackHandle>(undefined);
  // コメントリストの高さをプレイヤーにそろえる
  const [playerBoxRef, playerHeight] = useElementHeight();
  // いま再生している位置（ファイルの先頭からの秒）。「テレビで再生」で続きから流すのに使う
  const positionRef = useRef<{ fileId: number; position: number }>(undefined);
  const channel = useMemo(
    () => channels.data?.find((c) => c.id === recorded.data?.channelId),
    [channels.data, recorded.data?.channelId],
  );
  const channelName = channel?.name;

  // 開いたらすぐ再生する。エンコード済みの mp4 があればそちらを選ぶ（TS は変換が要り、始まるまで時間がかかる）
  const files = recorded.data?.videoFiles;
  // エンコードが終わったら、登録された mp4 がファイルの一覧に出るよう録画を取り直す
  const encodedId = archive?.state === 'done' ? archive.encodedVideoFileId : undefined;
  const encodedListed = encodedId === undefined || files?.some((file) => file.id === encodedId);
  const refetchRecorded = recorded.refetch;
  useEffect(() => {
    if (!encodedListed) void refetchRecorded();
  }, [encodedListed, refetchRecorded]);
  const playingFile =
    files?.find((file) => file.id === playingFileId) ??
    // Kagami がエンコードした mp4 は字幕と副音声も使えるので、ほかの mp4 より先に選ぶ
    files?.find((file) => file.id === archive?.encodedVideoFileId) ??
    files?.find((file) => file.type === 'encoded') ??
    files?.find((file) => file.type === 'ts');
  // CM の区間。mp4 にエンコードしてから 1 回だけ検出し、その mp4 を再生しているときに出す。NHK では出さない
  const playingDurationQuery = useVideoDuration(playingFile?.id);
  const playingDuration = playingDurationQuery.data;
  const playingDurationAt = playingDurationQuery.dataUpdatedAt;
  const cm = useRecordedCm({
    recordedId,
    targetFileId: cmTargetFile(files, archive?.encodedVideoFileId)?.id,
    playingFileId: playingFile?.id,
    // mp4 へのエンコードをあきらめた録画は、検出を待たない
    awaitingFile: !(archive && archiveGaveUp(archive)),
    duration: playingDuration,
    lateStart:
      recorded.data !== undefined &&
      startedLate(
        recorded.data.startAt,
        fileStartAt(
          recorded.data,
          playingFile?.id,
          archive,
          playingDuration,
          recorded.data.isRecording ? playingDurationAt : undefined,
        ),
      ),
    noCm: hasNoCm(channel),
  });

  if (recorded.error) return <p className="page error">{recorded.error.message}</p>;
  if (recorded.isPending) return <p className="page muted">{t('common.loading')}</p>;

  const item = recorded.data;
  const thumbnail = item.thumbnails?.[0];
  const error = setProtected.error ?? deleteRecorded.error;
  const drop = item.dropLog;
  const pending = pendingArchive(archive, item);
  // 保存用のエンコードが終わった元の TS を消す日時（保護していれば消さない）
  const tsDeleteAt =
    archive?.state === 'done' &&
    archive.doneAt !== undefined &&
    meta.data?.archiveTsRetentionMs !== undefined &&
    !item.isProtected
      ? archive.doneAt + meta.data.archiveTsRetentionMs
      : undefined;

  return (
    // ライブ視聴と同じく、右側（狭い画面では下）にコメントリストと関連する録画を並べる。
    // 狭い画面では左の列の囲みをなくし、プレイヤー → 番組情報 → コメントリスト → そのほか → 関連する録画の順にする
    <article className="recorded-detail mx-auto grid max-w-[96rem] gap-6 p-4 max-lg:gap-4 lg:grid-cols-[minmax(0,1fr)_29rem] lg:grid-rows-[auto_1fr]">
      <div className="flex min-w-0 flex-col gap-4 max-lg:contents lg:row-span-2">
        <div ref={playerBoxRef} className="max-lg:order-1">
          {playingFile ? (
            <RecordedPlayer
              key={playingFile.id}
              file={playingFile}
              recorded={item}
              channelName={channelName}
              playback={playbackRef}
              cm={cm.ranges}
              onPosition={(position) => {
                positionRef.current = { fileId: playingFile.id, position };
              }}
            />
          ) : (
            thumbnail !== undefined && (
              <img className="recorded-detail-thumbnail" src={thumbnailUrl(thumbnail)} alt="" />
            )
          )}
        </div>
        <header className="max-lg:order-2">
          <p className="list-meta">
            {channelName}　{formatRange(item.startAt, item.endAt)}（
            {formatDuration(item.endAt - item.startAt)}）
            {item.isRecording && (
              <span className="badge badge-danger">{t('recorded.badge.recording')}</span>
            )}
            {item.isEncoding && <span className="badge">{t('recorded.badge.encoding')}</span>}
            {item.isProtected && <span className="badge">{t('recorded.badge.protected')}</span>}
            {archive?.state === 'encoding' && (
              <span className="badge">{t('recorded.badge.archiving')}</span>
            )}
            {archive && archiveGaveUp(archive) && (
              <span className="badge badge-danger" title={archive.error}>
                {t('recorded.badge.archiveFailed')}
              </span>
            )}
          </p>
          <h1>
            {item.name}
            {/* CM を検出し終えるまで、タイトルの右に出す。検出したら CM の区間を再生バーに黄色で出す */}
            {cm.state === 'detecting' && (
              <span
                role="img"
                className="ml-2 inline-flex align-middle text-yellow-500"
                title={t('cm.detecting')}
                aria-label={t('cm.detecting')}
              >
                <LoaderCircle className="size-5 animate-spin" aria-hidden />
              </span>
            )}
          </h1>
          <div className="mt-2 flex flex-wrap items-center gap-x-4 gap-y-2">
            <FavoriteButton recordedId={item.id} />
            {owner !== undefined && (
              <span className="list-meta inline-flex items-center gap-1.5">
                {t('recorded.reservedBy')}
                <PersonLabel userId={owner} />
              </span>
            )}
            <FolderLink recordedId={item.id} />
            {/* TV を登録していれば、右端に「テレビで再生」を出す */}
            <div className="ml-auto">
              <PlayOnTvButton
                recordedId={item.id}
                videoFileId={playingFile?.id}
                position={() => {
                  const current = positionRef.current;
                  return tvStartPosition(
                    current && current.fileId === playingFile?.id ? current.position : undefined,
                    meta.data?.progress[item.id],
                    playingDuration,
                  );
                }}
              />
            </div>
          </div>
        </header>

        <div className="flex min-w-0 flex-col gap-4 max-lg:order-4">
          {error && <p className="error">{error.message}</p>}
          {/* 保護と削除は管理者だけ（server でも断る） */}
          {isAdmin && (
            <div className="list-actions">
              <label className="switch">
                <input
                  type="checkbox"
                  checked={item.isProtected}
                  disabled={setProtected.isPending}
                  onChange={(e) =>
                    setProtected.mutate({ recordedId: item.id, protect: e.target.checked })
                  }
                />
                {t('recorded.protect')}
              </label>
              <FolderSelect recordedId={item.id} />
              <button
                type="button"
                className="danger"
                disabled={deleteRecorded.isPending || item.isRecording || item.isProtected}
                title={item.isProtected ? t('recorded.delete.protected') : undefined}
                onClick={() =>
                  // ゴミ箱から戻せるので確認は出さない。消した録画のページに戻れないよう、履歴を置き換えて一覧へ
                  deleteRecorded.mutate(item.id, {
                    onSuccess: () =>
                      navigate('/recorded', {
                        replace: true,
                        state: { trashed: { id: item.id, name: item.name } } satisfies TrashedState,
                      }),
                  })
                }
              >
                {t('common.delete')}
              </button>
            </div>
          )}

          {item.description && <p>{item.description}</p>}
          {item.extended && <pre className="program-dialog-extended">{item.extended}</pre>}

          <section>
            <h2>{t('recorded.files')}</h2>
            <ul className="list">
              {item.videoFiles?.map((file) => (
                <li key={file.id} className="list-row">
                  <div>
                    <p className="list-title">{fileLabel(file.name)}</p>
                    <p className="list-meta">
                      {file.type === 'ts' ? t('recorded.file.ts') : t('recorded.file.encoded')}　
                      {formatBytes(file.size)}
                      {archive?.state === 'done' && file.id === archive.encodedVideoFileId && (
                        <>　{archiveExtras(archive)}</>
                      )}
                      {tsDeleteAt !== undefined && file.id === archive?.tsVideoFileId && (
                        <>
                          　{t('recorded.file.deleteAt', { time: formatDateTimeShort(tsDeleteAt) })}
                        </>
                      )}
                    </p>
                  </div>
                  <div className="list-actions">
                    <button
                      type="button"
                      className="primary"
                      disabled={file.id === playingFile?.id}
                      onClick={() => setPlayingFileId(file.id)}
                    >
                      {t('recorded.play')}
                    </button>
                    <a className="button" href={videoDownloadUrl(file.id)} download>
                      {t('recorded.download')}
                    </a>
                  </div>
                </li>
              ))}
              {pending && <PendingArchiveRow recordedId={item.id} pending={pending} />}
            </ul>
            {drop && (
              <p className="list-meta">
                {t('recorded.dropLog', {
                  drop: drop.dropCnt,
                  error: drop.errorCnt,
                  scrambling: drop.scramblingCnt,
                })}
              </p>
            )}
          </section>
        </div>
      </div>

      {playingFile && savedComments.available && (
        <div className="min-w-0 max-lg:order-3 lg:self-start">
          <CommentList
            feed={{ comments: savedComments.comments, loading: false }}
            programStart={item.startAt}
            handle={playbackRef}
            height={playerHeight || undefined}
          />
        </div>
      )}
      <aside className="min-w-0 max-lg:order-5 lg:col-start-2 lg:self-start">
        <RelatedRecordings recordedId={item.id} />
      </aside>
    </article>
  );
};

/** Kagami がエンコードした mp4 は、EPGStation では見分けられるよう「Kagami H.264」と登録している */
const archiveViewName = 'Kagami H.264';
const fileLabel = (name: string) => (name === archiveViewName ? 'MP4 (H.264)' : name);

/** Kagami が保存用にエンコードした mp4 に、別に残したもの */
const archiveExtras = (archive: RecordedArchive) =>
  [
    archive.captions && t('recorded.archive.captions'),
    archive.subAudio && t('recorded.archive.subAudio'),
  ]
    .filter(Boolean)
    .join(t('recorded.archive.separator')) || '';

const formatDateTimeShort = (ms: number) => `${formatDate(ms)} ${formatTime(ms)}`;

/** 録画が入っているフォルダへのリンク */
const FolderLink = ({ recordedId }: { recordedId: number }) => {
  const folders = useFolders();
  const folderId = folders.data?.recorded[recordedId];
  const folder = folders.data?.folders.find((f) => f.id === folderId);
  if (!folder) return null;
  return (
    <Link
      to={`/recorded/folders/${folder.id}`}
      className="list-meta inline-flex items-center gap-1.5"
    >
      <FolderIcon className="size-3.5" aria-hidden />
      {folder.name}
    </Link>
  );
};

/** 録画を入れるフォルダを選ぶ（管理者だけ。server でも断る） */
const FolderSelect = ({ recordedId }: { recordedId: number }) => {
  const folders = useFolders();
  const setFolder = useSetRecordedFolder();
  const current = folders.data?.recorded[recordedId] ?? '';
  if (!folders.data || folders.data.folders.length === 0) return null;
  return (
    <label className="inline-flex items-center gap-1.5">
      <FolderIcon className="size-4 text-muted-foreground" aria-label={t('folder.label')} />
      <select
        value={current}
        disabled={setFolder.isPending}
        onChange={(e) => setFolder.mutate({ recordedId, folderId: e.target.value })}
      >
        <option value="">{t('folder.none')}</option>
        {folders.data.folders.map((f) => (
          <option key={f.id} value={f.id}>
            {f.name}
          </option>
        ))}
      </select>
      {setFolder.error && <span className="error">{setFolder.error.message}</span>}
    </label>
  );
};

/**
 * 録画を TV で流すボタン。いま見ている位置（なければ前回の続き）から流し、そのリモコンのページへ移る。
 * TV が 2 台以上なら、押すと TV を選ぶ。流せない TV（つながっていない）は理由を出して選べなくする
 */
const PlayOnTvButton = ({
  recordedId,
  videoFileId,
  position,
}: {
  recordedId: number;
  videoFileId: number | undefined;
  /** 流し始める位置（秒）。押したときに読む */
  position: () => number;
}) => {
  // タブが隠れているあいだは SSE を切る（同じサイトへの接続の数には上限がある）
  const tvs = useTvs(usePageVisible());
  const control = useControlTv();
  const navigate = useNavigate();
  if (!tvs.data || tvs.data.length === 0) return null;

  const play = (tv: Tv) => {
    if (videoFileId === undefined) return;
    control.mutate(
      {
        id: tv.id,
        control: recordedControl(tv, { id: recordedId, videoFileId, position: position() }),
      },
      // ここのプレイヤーは止め、TV のリモコンで続きを操作する
      { onSuccess: () => navigate(`/remote/${tv.id}`) },
    );
  };
  const label = (
    <>
      <TvIcon aria-hidden />
      {t('tv.playOn.button')}
    </>
  );
  const error = control.error && (
    <p role="alert" className="error m-0 text-sm">
      {control.error.message}
    </p>
  );

  const [only] = tvs.data;
  if (tvs.data.length === 1 && only) {
    const reason = playOnTvUnavailableReason(only, videoFileId);
    return (
      <div className="flex flex-col items-end gap-1">
        <Button
          variant="outline"
          size="sm"
          disabled={reason !== undefined || control.isPending}
          title={reason}
          onClick={() => play(only)}
        >
          {label}
        </Button>
        {reason && (
          <p className="m-0 max-w-80 text-right text-xs text-muted-foreground">{reason}</p>
        )}
        {error}
      </div>
    );
  }
  return (
    <div className="flex flex-col items-end gap-1">
      <DropdownMenu modal={false}>
        <DropdownMenuTrigger asChild>
          <Button variant="outline" size="sm" disabled={control.isPending}>
            {label}
          </Button>
        </DropdownMenuTrigger>
        <DropdownMenuContent align="end">
          <DropdownMenuLabel>{t('tv.playOn.choose')}</DropdownMenuLabel>
          {tvs.data.map((tv) => {
            const reason = playOnTvUnavailableReason(tv, videoFileId);
            return (
              <DropdownMenuItem
                key={tv.id}
                disabled={reason !== undefined}
                onSelect={() => play(tv)}
              >
                <TvIcon aria-hidden />
                <div className="min-w-0">
                  <p className="m-0">{tv.name}</p>
                  {reason && <p className="m-0 max-w-64 text-xs text-muted-foreground">{reason}</p>}
                </div>
              </DropdownMenuItem>
            );
          })}
        </DropdownMenuContent>
      </DropdownMenu>
      {error}
    </div>
  );
};

/** お気に入りの☆。押すと切り替わり、お気に入りにした人の数を出す */
const FavoriteButton = ({ recordedId }: { recordedId: number }) => {
  const meta = useRecordedMeta();
  const setFavorite = useSetFavorite();
  const on = meta.data?.myFavorites.includes(String(recordedId)) ?? false;
  const count = meta.data?.favorites[recordedId] ?? 0;
  const label = t(on ? 'recorded.favorite.remove' : 'recorded.favorite.add');
  return (
    <Button
      variant="outline"
      size="sm"
      aria-pressed={on}
      aria-label={label}
      title={label}
      disabled={!meta.data}
      className="rounded-full"
      onClick={() => setFavorite.mutate({ recordedId, on: !on })}
    >
      <Star className={cn(on && 'fill-amber-400 text-amber-400')} />
      <span className="tabular-nums">{count}</span>
    </Button>
  );
};

/**
 * まだできていない「MP4 (H.264)」の項目。エンコードの状態を出し、あきらめた録画は管理者が再試行できる。
 * やり直しても失敗する録画（録画中、元の TS がない）は、押せなくして理由を出す
 */
const PendingArchiveRow = ({
  recordedId,
  pending,
}: {
  recordedId: number;
  pending: PendingArchive;
}) => {
  const isAdmin = useIsAdmin();
  const retry = useRetryArchive();
  const status =
    pending.state === 'encoding'
      ? t('recorded.archive.encoding')
      : pending.state === 'waiting'
        ? t('recorded.archive.waiting')
        : t('recorded.archive.failed');
  const error = pending.state === 'failed' ? pending.error : undefined;
  const blocked = pending.state === 'failed' ? pending.blocked : undefined;
  const label =
    pending.state === 'encoding'
      ? t('recorded.archive.encodingButton')
      : pending.state === 'waiting' || retry.isPending
        ? t('recorded.archive.waitingButton')
        : t('recorded.archive.retry');
  return (
    <li className="list-row">
      <div className="min-w-0">
        <p className="list-title">{fileLabel(archiveViewName)}</p>
        <p className={cn('list-meta', pending.state === 'failed' && 'error')}>{status}</p>
        {/* エラーは長く、ログのまま読めるほうが分かりやすいので、折り返したコードブロックで出す */}
        {error && (
          <pre className="mt-1 rounded bg-muted px-2 py-1 font-mono text-xs break-all whitespace-pre-wrap">
            <code>{error}</code>
          </pre>
        )}
        {isAdmin && blocked && (
          <p className="list-meta">{t(`recorded.archive.blocked.${blocked}`)}</p>
        )}
        {retry.error && <p className="error">{retry.error.message}</p>}
      </div>
      {isAdmin && (
        <div className="list-actions">
          <button
            type="button"
            disabled={pending.state !== 'failed' || blocked !== undefined || retry.isPending}
            onClick={() => retry.mutate(recordedId)}
          >
            {label}
          </button>
        </div>
      )}
    </li>
  );
};
