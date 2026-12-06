import { useState } from 'react';
import { RECORDED_PAGE_SIZE, useRecordedList } from '../../api/epgstation/queries.ts';
import { t } from '../../i18n/index.ts';
import { useDebounced } from '../../lib/useDebounced.ts';
import { FolderGrid } from './FolderGrid.tsx';
import { Pager } from './Pager.tsx';
import { RecordedCard } from './RecordedCard.tsx';
import { RecordedTabs } from './RecordedTabs.tsx';
import { StorageLimitPanel, StorageSummary } from './StorageStatus.tsx';
import { TrashedNotice } from './TrashedNotice.tsx';

export const RecordedPage = () => {
  const [input, setInput] = useState('');
  const keyword = useDebounced(input.trim());
  const [page, setPage] = useState(0);
  const recorded = useRecordedList({ keyword, page });
  const pageCount = recorded.data ? Math.ceil(recorded.data.total / RECORDED_PAGE_SIZE) : 0;

  return (
    <section className="page">
      <RecordedTabs />
      <TrashedNotice />
      <div className="page-header">
        <h1>{t('recorded.title', { count: recorded.data?.total ?? '' })}</h1>
        <StorageSummary />
      </div>
      <StorageLimitPanel />
      <input
        type="search"
        className="search"
        value={input}
        placeholder={t('recorded.search')}
        onChange={(e) => {
          setInput(e.target.value);
          setPage(0);
        }}
      />

      {keyword === '' && <FolderGrid />}

      {recorded.error && <p className="error">{recorded.error.message}</p>}
      {recorded.isPending && <p className="muted">{t('common.loading')}</p>}
      {recorded.data?.records.length === 0 && recorded.data.total === 0 && (
        <p className="muted">{keyword === '' ? t('recorded.empty') : t('recorded.empty.search')}</p>
      )}

      <ul className="recorded-grid">
        {recorded.data?.records.map((item) => (
          <li key={item.id}>
            <RecordedCard item={item} />
          </li>
        ))}
      </ul>

      <Pager page={page} pageCount={pageCount} onChange={setPage} />
    </section>
  );
};
