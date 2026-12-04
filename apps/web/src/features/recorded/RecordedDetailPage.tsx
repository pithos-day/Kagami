import { useMemo, useState } from 'react';
import { useNavigate, useParams } from 'react-router';
import {
  useChannels,
  useDeleteRecorded,
  useRecorded,
  useSetRecordedProtected,
} from '../../api/epgstation/queries.ts';
import { thumbnailUrl, videoDownloadUrl } from '../../api/epgstation/urls.ts';
import { formatBytes, formatDuration } from '../../lib/format.ts';
import { formatRange } from '../../lib/time.ts';
import { useIsAdmin } from '../auth/currentUser.ts';
import { RecordedPlayer } from './RecordedPlayer.tsx';

export const RecordedDetailPage = () => {
  const recordedId = Number(useParams().recordedId);
  const navigate = useNavigate();
  const recorded = useRecorded(recordedId);
  const channels = useChannels();
  const setProtected = useSetRecordedProtected();
  const deleteRecorded = useDeleteRecorded();
  const isAdmin = useIsAdmin();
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
  const playingFile = item.videoFiles?.find((file) => file.id === playingFileId);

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
        </p>
        <h1>{item.name}</h1>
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
            onClick={() => {
              if (
                window.confirm(
                  `「${item.name}」を削除しますか？録画ファイルも削除され、元に戻せません。`,
                )
              ) {
                deleteRecorded.mutate(item.id, { onSuccess: () => navigate('/recorded') });
              }
            }}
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
                <p className="list-title">{file.name}</p>
                <p className="list-meta">
                  {file.type === 'ts' ? '元の TS' : 'エンコード済み'}　{formatBytes(file.size)}
                </p>
              </div>
              <div className="list-actions">
                <button
                  type="button"
                  className="primary"
                  disabled={file.id === playingFileId}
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
