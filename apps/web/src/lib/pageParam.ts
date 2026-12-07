/**
 * 一覧のページ番号を URL の ?page= に持たせる。
 * 戻る・進むや再読み込みで同じページを開き直せるようにするため。
 * URL では 1 から数え、1 ページ目は ?page= を付けない。コードの中では 0 から数える
 */
export const pageFromParams = (params: URLSearchParams): number => {
  const n = Number(params.get('page'));
  return Number.isInteger(n) && n >= 1 ? n - 1 : 0;
};

/** params の ?page= を page（0 から数える）に変えた新しい URLSearchParams を返す */
export const withPage = (params: URLSearchParams, page: number): URLSearchParams => {
  const next = new URLSearchParams(params);
  if (page > 0) next.set('page', String(page + 1));
  else next.delete('page');
  return next;
};
