import { useMemo, useState } from 'react';
import { Link } from 'react-router';
import {
  RECORDED_PAGE_SIZE,
  useChannels,
  useRecordedList,
  useStorages,
} from '../../api/epgstation/queries.ts';
import { thumbnailUrl } from '../../api/epgstation/urls.ts';
import { formatBytes } from '../../lib/format.ts';
import { formatRange } from '../../lib/time.ts';
import { useDebounced } from '../../lib/useDebounced.ts';

export const RecordedPage = () => {
  const [input, setInput] = useState('');
  const keyword = useDebounced(input.trim());
  const [page, setPage] = useState(0);
  const recorded = useRecordedList({ keyword, page });
  const channels = useChannels();
  const channelNames = useMemo(
    () => new Map(channels.data?.map((channel) => [channel.id, channel.name])),
    [channels.data],
  );
  const pageCount = recorded.data ? Math.ceil(recorded.data.total / RECORDED_PAGE_SIZE) : 0;

  return (
    <section className="page">
      <div className="page-header">
        <h1>録画 {recorded.data?.total ?? ''} 件</h1>
        <StorageSummary />
      </div>
      <input
        type="search"
        className="search"
        value={input}
        placeholder="録画を検索"
        onChange={(e) => {
          setInput(e.target.value);
          setPage(0);
        }}
      />

      {recorded.error && <p className="error">{recorded.error.message}</p>}
      {recorded.isPending && <p className="muted">読み込み中…</p>}
      {recorded.data?.records.length === 0 && (
        <p className="muted">
          {keyword === '' ? '録画はありません。' : '一致する録画はありません。'}
        </p>
      )}

      <ul className="recorded-grid">
        {recorded.data?.records.map((item) => {
          const size = item.videoFiles?.reduce((sum, file) => sum + file.size, 0) ?? 0;
          const thumbnail = item.thumbnails?.[0];
          return (
            <li key={item.id}>
              <Link to={`/recorded/${item.id}`} className="recorded-card">
                <div className="thumbnail">
                  {thumbnail !== undefined && (
                    <img src={thumbnailUrl(thumbnail)} alt="" loading="lazy" />
                  )}
                  <div className="thumbnail-badges">
                    {item.isRecording && <span className="badge badge-danger">録画中</span>}
                    {item.isEncoding && <span className="badge">エンコード中</span>}
                    {item.isProtected && <span className="badge">保護</span>}
                  </div>
                </div>
                <p className="list-meta">
                  {formatRange(item.startAt, item.endAt)}　
                  {item.channelId !== undefined &&
                    (channelNames.get(item.channelId) ?? item.channelId)}
                </p>
                <p className="recorded-card-title">{item.name}</p>
                {size > 0 && <p className="list-meta">{formatBytes(size)}</p>}
              </Link>
            </li>
          );
        })}
      </ul>

      {pageCount > 1 && (
        <nav className="pager">
          <button type="button" disabled={page === 0} onClick={() => setPage(page - 1)}>
            前へ
          </button>
          <span className="muted">
            {page + 1} / {pageCount}
          </span>
          <button type="button" disabled={page + 1 >= pageCount} onClick={() => setPage(page + 1)}>
            次へ
          </button>
        </nav>
      )}
    </section>
  );
};

const StorageSummary = () => {
  const storages = useStorages();
  return (
    <div className="storages">
      {storages.data?.items.map((storage) => (
        <div key={storage.name} className="storage" title={storage.name}>
          <meter min={0} max={storage.total} value={storage.used} high={storage.total * 0.9} />
          <span className="list-meta">
            空き {formatBytes(storage.available)} / {formatBytes(storage.total)}
          </span>
        </div>
      ))}
    </div>
  );
};
