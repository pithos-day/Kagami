import { useMemo, useState } from 'react';
import { Link, useSearchParams } from 'react-router';
import { useSearchPrograms } from '../../api/epgstation/queries.ts';
import { ProgramList } from '../../components/ProgramList.tsx';
import { useDebounced } from '../../lib/useDebounced.ts';
import { useIsAdmin } from '../auth/currentUser.ts';

/** 番組をキーワードで探す。キーワードは URL に残し、戻ったときも同じ結果を出す */
export const SearchPage = () => {
  const [params, setParams] = useSearchParams();
  const isAdmin = useIsAdmin();
  const keyword = params.get('q') ?? '';
  const [withDescription, setWithDescription] = useState(params.get('desc') === '1');
  const debounced = useDebounced(keyword.trim());

  const option = useMemo(
    () =>
      debounced === ''
        ? undefined
        : { keyword: debounced, name: true, description: withDescription },
    [debounced, withDescription],
  );
  const result = useSearchPrograms(option);
  const programs = option ? (result.data ?? []) : [];

  const update = (q: string, desc: boolean) => {
    const next = new URLSearchParams();
    if (q) next.set('q', q);
    if (desc) next.set('desc', '1');
    setParams(next, { replace: true });
  };

  return (
    <section className="page">
      <div className="page-header">
        <h1>番組検索</h1>
        {isAdmin && debounced && (
          <Link to={`/rules/new?keyword=${encodeURIComponent(debounced)}`} className="button">
            このキーワードでルールを作る
          </Link>
        )}
      </div>
      <div className="inline-fields">
        <input
          type="search"
          value={keyword}
          placeholder="番組名で検索"
          aria-label="キーワード"
          // biome-ignore lint/a11y/noAutofocus: 検索だけのページなので、開いたらすぐ入力できるようにする
          autoFocus
          onChange={(e) => update(e.target.value, withDescription)}
        />
        <label className="inline-fields">
          <input
            type="checkbox"
            checked={withDescription}
            onChange={(e) => {
              setWithDescription(e.target.checked);
              update(keyword, e.target.checked);
            }}
          />
          番組の説明も探す
        </label>
      </div>

      {result.error && <p className="error">{result.error.message}</p>}
      {option && result.isPending && <p className="muted">検索中…</p>}
      {option && result.data && programs.length === 0 && (
        <p className="muted">見つかりませんでした。</p>
      )}
      {programs.length > 0 && (
        <>
          <p className="list-meta">{programs.length} 件</p>
          <ProgramList programs={programs} />
        </>
      )}
    </section>
  );
};
