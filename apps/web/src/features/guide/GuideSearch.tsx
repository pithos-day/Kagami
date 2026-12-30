import { useEffect, useMemo, useRef, useState } from 'react';
import { Link } from 'react-router';
import type { Program } from '../../api/epgstation/client.ts';
import { useSearchPrograms } from '../../api/epgstation/queries.ts';
import { t } from '../../i18n/index.ts';
import { formatRange } from '../../lib/time.ts';
import { useDebounced } from '../../lib/useDebounced.ts';
import { useIsAdmin } from '../auth/currentUser.ts';

type Props = {
  /** 番組表に出ている範囲。範囲外の番組は選べない */
  rangeStart: number;
  rangeEnd: number;
  channelNames: ReadonlyMap<number, string>;
  /** 結果を選んだら、番組表のその位置へ移る */
  onSelect: (program: Program) => void;
};

/** 番組表の右上の検索。結果はポップアップで出し、選ぶと番組表のその番組へジャンプする */
export const GuideSearch = ({ rangeStart, rangeEnd, channelNames, onSelect }: Props) => {
  const isAdmin = useIsAdmin();
  const [keyword, setKeyword] = useState('');
  const [withDescription, setWithDescription] = useState(false);
  const [open, setOpen] = useState(false);
  const rootRef = useRef<HTMLDivElement>(null);
  const debounced = useDebounced(keyword.trim());

  const option = useMemo(
    () =>
      debounced === ''
        ? undefined
        : { keyword: debounced, name: true, description: withDescription },
    [debounced, withDescription],
  );
  const result = useSearchPrograms(option);
  const programs = (option ? (result.data ?? []) : []).filter(
    (program) => program.endAt > rangeStart && program.startAt < rangeEnd,
  );

  // ポップアップの外を押したら閉じる
  useEffect(() => {
    if (!open) return;
    const close = (e: PointerEvent) => {
      if (!rootRef.current?.contains(e.target as Node)) setOpen(false);
    };
    document.addEventListener('pointerdown', close);
    return () => document.removeEventListener('pointerdown', close);
  }, [open]);

  return (
    <div className="guide-search" ref={rootRef}>
      <input
        type="search"
        value={keyword}
        placeholder={t('guide.search')}
        aria-label={t('guide.search')}
        onFocus={() => setOpen(true)}
        onChange={(e) => {
          setKeyword(e.target.value);
          setOpen(true);
        }}
        onKeyDown={(e) => {
          if (e.key === 'Escape') setOpen(false);
        }}
      />
      {open && option && (
        <div className="guide-search-popup" role="dialog" aria-label={t('guide.search.results')}>
          <div className="guide-search-options">
            <label className="guide-search-check">
              <input
                type="checkbox"
                checked={withDescription}
                onChange={(e) => setWithDescription(e.target.checked)}
              />
              {t('guide.search.description')}
            </label>
            {isAdmin && (
              <Link to={`/reserves/rules/new?keyword=${encodeURIComponent(debounced)}`}>
                {t('guide.search.createRule')}
              </Link>
            )}
          </div>
          {result.error && <p className="error">{result.error.message}</p>}
          {result.isPending && <p className="muted">{t('common.searching')}</p>}
          {result.data && programs.length === 0 && (
            <p className="muted">{t('guide.search.empty')}</p>
          )}
          {programs.length > 0 && (
            <ul className="guide-search-results">
              {programs.map((program) => (
                <li key={program.id}>
                  <button
                    type="button"
                    className="guide-search-result"
                    onClick={() => {
                      onSelect(program);
                      setOpen(false);
                    }}
                  >
                    <span className="list-meta">
                      {formatRange(program.startAt, program.endAt)}
                      {'　'}
                      {channelNames.get(program.channelId) ?? program.channelId}
                    </span>
                    <span className="list-title">{program.name}</span>
                  </button>
                </li>
              ))}
            </ul>
          )}
        </div>
      )}
    </div>
  );
};
