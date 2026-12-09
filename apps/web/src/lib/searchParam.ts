/**
 * 一覧の絞り込みや並び順を URL の検索パラメーターに持たせる。
 * 再読み込みや戻る・進むで同じ一覧を開き直せるようにするため。
 * 既定値のときはパラメーターを付けず、URL を短く保つ
 */

/** params の key を allowed のどれかとして読む。無いときや知らない値のときは fallback */
export const choiceFromParams = <T extends string>(
  params: URLSearchParams,
  key: string,
  allowed: readonly T[],
  fallback: T,
): T => {
  const value = params.get(key);
  return allowed.find((a) => a === value) ?? fallback;
};

/** params の key を value に変えた新しい URLSearchParams を返す。value が fallback なら消す */
export const withParam = (
  params: URLSearchParams,
  key: string,
  value: string,
  fallback = '',
): URLSearchParams => {
  const next = new URLSearchParams(params);
  if (value === fallback) next.delete(key);
  else next.set(key, value);
  return next;
};
