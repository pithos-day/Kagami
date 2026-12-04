import { useMemo, useState } from 'react';
import { RECORDED_PAGE_SIZE, useChannels, useRecordedList } from '../../api/epgstation/queries.ts';
import { useDebounced } from '../../lib/useDebounced.ts';
import { RecordedCard } from './RecordedCard.tsx';
import { RecordedTabs } from './RecordedTabs.tsx';
import { StorageLimitPanel, StorageSummary } from './StorageStatus.tsx';
import { TrashedNotice } from './TrashedNotice.tsx';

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
      <RecordedTabs />
      <TrashedNotice />
      <div className="page-header">
        <h1>録画 {recorded.data?.total ?? ''} 件</h1>
        <StorageSummary />
      </div>
      <StorageLimitPanel />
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
      {recorded.data?.records.length === 0 && recorded.data.total === 0 && (
        <p className="muted">
          {keyword === '' ? '録画はありません。' : '一致する録画はありません。'}
        </p>
      )}

      <ul className="recorded-grid">
        {recorded.data?.records.map((item) => (
          <li key={item.id}>
            <RecordedCard
              item={item}
              channelName={
                item.channelId !== undefined ? channelNames.get(item.channelId) : undefined
              }
            />
          </li>
        ))}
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
