import { t } from '../../i18n/index.ts';

/** 録画の一覧のページ送り。1 ページに収まるときは出さない */
export const Pager = ({
  page,
  pageCount,
  onChange,
}: {
  page: number;
  pageCount: number;
  onChange: (page: number) => void;
}) =>
  pageCount > 1 ? (
    <nav className="pager">
      <button type="button" disabled={page === 0} onClick={() => onChange(page - 1)}>
        {t('common.prev')}
      </button>
      <span className="muted">
        {page + 1} / {pageCount}
      </span>
      <button type="button" disabled={page + 1 >= pageCount} onClick={() => onChange(page + 1)}>
        {t('common.next')}
      </button>
    </nav>
  ) : null;
