import { cn } from 'cn';
import { Star } from 'lucide-react';
import { useMemo, useState } from 'react';
import { useNavigate, useParams } from 'react-router';
import {
  useChannels,
  useDeleteRecorded,
  useRecorded,
  useSetRecordedProtected,
} from '../../api/epgstation/queries.ts';
import { thumbnailUrl, videoDownloadUrl } from '../../api/epgstation/urls.ts';
import {
  type RecordedArchive,
  useRecordedMeta,
  useSetFavorite,
} from '../../api/kagami/recorded.ts';
import { PersonLabel } from '../../components/PersonLabel.tsx';
import { Button } from '../../components/ui/button.tsx';
import { t } from '../../i18n/index.ts';
import { formatBytes, formatDuration } from '../../lib/format.ts';
import { formatDate, formatRange, formatTime } from '../../lib/time.ts';
import { useIsAdmin } from '../auth/currentUser.ts';
import { RecordedPlayer } from './RecordedPlayer.tsx';
import type { TrashedState } from './TrashedNotice.tsx';

export const RecordedDetailPage = () => {
  const recordedId = Number(useParams().recordedId);
  const navigate = useNavigate();
  const recorded = useRecorded(recordedId);
  const channels = useChannels();
  const setProtected = useSetRecordedProtected();
  const deleteRecorded = useDeleteRecorded();
  const isAdmin = useIsAdmin();
  const meta = useRecordedMeta();
  const owner = meta.data?.owners[recordedId];
  const archive = meta.data?.archives[recordedId];
  const [playingFileId, setPlayingFileId] = useState<number>();
  const channelName = useMemo(
    () => channels.data?.find((channel) => channel.id === recorded.data?.channelId)?.name,
    [channels.data, recorded.data?.channelId],
  );

  if (recorded.error) return <p className="page error">{recorded.error.message}</p>;
  if (recorded.isPending) return <p className="page muted">読み込み中…</p>;

  const item = recorded.data;
  const thumbnail = item.thumbnails?.[0];
  const error = setProtected.error ?? deleteRecorded.error;
  const drop = item.dropLog;
  // 開いたらすぐ再生する。エンコード済みの mp4 があればそちらを選ぶ（TS は変換が要り、始まるまで時間がかかる）
  const playingFile =
    item.videoFiles?.find((file) => file.id === playingFileId) ??
    // Kagami がエンコードした mp4 は字幕と副音声も使えるので、ほかの mp4 より先に選ぶ
    item.videoFiles?.find((file) => file.id === archive?.encodedVideoFileId) ??
    item.videoFiles?.find((file) => file.type === 'encoded') ??
    item.videoFiles?.find((file) => file.type === 'ts');

  return (
    <article className="page recorded-detail">
      {playingFile ? (
        <RecordedPlayer key={playingFile.id} file={playingFile} recorded={item} />
      ) : (
        thumbnail !== undefined && (
          <img className="recorded-detail-thumbnail" src={thumbnailUrl(thumbnail)} alt="" />
        )
      )}
      <header>
        <p className="list-meta">
          {channelName}　{formatRange(item.startAt, item.endAt)}（
          {formatDuration(item.endAt - item.startAt)}）
          {item.isRecording && <span className="badge badge-danger">録画中</span>}
          {item.isEncoding && <span className="badge">エンコード中</span>}
          {item.isProtected && <span className="badge">保護</span>}
          {archive?.state === 'encoding' && <span className="badge">保存用にエンコード中</span>}
          {archive?.state === 'failed' && (archive.permanent || archive.attempts >= 3) && (
            <span className="badge badge-danger" title={archive.error}>
              保存用のエンコードに失敗
            </span>
          )}
        </p>
        <h1>{item.name}</h1>
        <div className="mt-2 flex flex-wrap items-center gap-x-4 gap-y-2">
          <FavoriteButton recordedId={item.id} />
          {owner !== undefined && (
            <span className="list-meta inline-flex items-center gap-1.5">
              {t('recorded.reservedBy')}
              <PersonLabel userId={owner} />
            </span>
          )}
        </div>
      </header>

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
            自動削除から保護する
          </label>
          <button
            type="button"
            className="danger"
            disabled={deleteRecorded.isPending || item.isRecording || item.isProtected}
            title={item.isProtected ? '保護を外すと削除できます' : undefined}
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
            削除
          </button>
        </div>
      )}

      {item.description && <p>{item.description}</p>}
      {item.extended && <pre className="program-dialog-extended">{item.extended}</pre>}

      <section>
        <h2>ファイル</h2>
        <ul className="list">
          {item.videoFiles?.map((file) => (
            <li key={file.id} className="list-row">
              <div>
                <p className="list-title">{fileLabel(file.name)}</p>
                <p className="list-meta">
                  {file.type === 'ts' ? '元の TS' : 'エンコード済み'}　{formatBytes(file.size)}
                  {archive?.state === 'done' && file.id === archive.encodedVideoFileId && (
                    <>　{archiveExtras(archive)}</>
                  )}
                  {archive?.state === 'done' &&
                    file.id === archive.tsVideoFileId &&
                    archive.doneAt !== undefined &&
                    meta.data?.archiveTsRetentionMs !== undefined &&
                    !item.isProtected && (
                      <>
                        　{formatDateTimeShort(archive.doneAt + meta.data.archiveTsRetentionMs)}{' '}
                        ごろ削除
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
                  再生
                </button>
                <a className="button" href={videoDownloadUrl(file.id)} download>
                  ダウンロード
                </a>
              </div>
            </li>
          ))}
        </ul>
        {drop && (
          <p className="list-meta">
            ドロップ {drop.dropCnt}　エラー {drop.errorCnt}　スクランブル {drop.scramblingCnt}
          </p>
        )}
      </section>
    </article>
  );
};

/** お気に入りの☆。押すと切り替わり、お気に入りにした人の数を出す */
/** Kagami がエンコードした mp4 は、EPGStation では見分けられるよう「Kagami H.264」と登録している */
const fileLabel = (name: string) => (name === 'Kagami H.264' ? 'H.264' : name);

/** Kagami が保存用にエンコードした mp4 に、別に残したもの */
const archiveExtras = (archive: RecordedArchive) =>
  [archive.captions && '字幕', archive.subAudio && '副音声'].filter(Boolean).join('・') || '';

const formatDateTimeShort = (ms: number) => `${formatDate(ms)} ${formatTime(ms)}`;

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
