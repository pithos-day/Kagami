import { useEffect, useRef, useState } from 'react';
import { useSearchParams } from 'react-router';
import { RECORDED_PAGE_SIZE, useRecordedList } from '../../api/epgstation/queries.ts';
import { t } from '../../i18n/index.ts';
import { pageFromParams, withPage } from '../../lib/pageParam.ts';
import { useDebounced } from '../../lib/useDebounced.ts';
import { FolderGrid } from './FolderGrid.tsx';
import { Pager } from './Pager.tsx';
import { RecordedCard } from './RecordedCard.tsx';
import { RecordedTabs } from './RecordedTabs.tsx';
import { StorageLimitPanel, StorageSummary } from './StorageStatus.tsx';
import { ThumbnailPatternSwitch } from './ThumbnailPatternSwitch.tsx';
import { TrashedNotice } from './TrashedNotice.tsx';
import { useThumbnailPattern } from './thumbnailPattern.ts';

export const RecordedPage = () => {
  // 検索語（?q=）とページ（?page=）は URL に持たせ、詳細から戻ったときに同じ一覧を開く
  const [searchParams, setSearchParams] = useSearchParams();
  const keyword = searchParams.get('q') ?? '';
  const page = pageFromParams(searchParams);
  const [input, setInput] = useState(keyword);
  const typed = useDebounced(input.trim());

  // 打ち終えた検索語を URL に書く。打つたびに履歴が増えないよう置き換え、1 ページ目に戻す
  const keywordRef = useRef(keyword);
  keywordRef.current = keyword;
  useEffect(() => {
    if (typed === keywordRef.current) return;
    setSearchParams(
      (prev) => {
        const next = withPage(prev, 0);
        if (typed === '') next.delete('q');
        else next.set('q', typed);
        return next;
      },
      { replace: true },
    );
  }, [typed, setSearchParams]);

  // ナビゲーションの「録画」を押したときなど、URL の検索語が外から変わったら入力欄も合わせる
  const [shownKeyword, setShownKeyword] = useState(keyword);
  if (keyword !== shownKeyword) {
    setShownKeyword(keyword);
    if (keyword !== input.trim()) setInput(keyword);
  }

  const recorded = useRecordedList({ keyword, page });
  // サムネイルの選び方（試験的な機能を出していなければ undefined）
  const pattern = useThumbnailPattern();
  const pageCount = recorded.data ? Math.ceil(recorded.data.total / RECORDED_PAGE_SIZE) : 0;

  return (
    <section className="page">
      {/* 右上はサムネイルの選び方の切り替え（試験的な機能を出しているときだけ） */}
      <div className="flex flex-wrap items-start justify-between gap-x-4">
        <RecordedTabs />
        <ThumbnailPatternSwitch />
      </div>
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
            <RecordedCard item={item} pattern={pattern} />
          </li>
        ))}
      </ul>

      <Pager
        page={page}
        pageCount={pageCount}
        onChange={(next) => setSearchParams((prev) => withPage(prev, next))}
      />
    </section>
  );
};
