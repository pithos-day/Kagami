import { useEffect } from 'react';
import { t } from '../../i18n/index.ts';
import { reloadWhenReachable } from '../../lib/loadFailure.ts';

/** エラーの画面を出してから再読み込みするまでの時間 */
const RELOAD_MS = 10_000;

/** TV の視聴用ページがエラーになったときの画面。操作する人がいないので、しばらくしたら自分で再読み込みする */
export const TvErrorPage = () => {
  useEffect(() => reloadWhenReachable(RELOAD_MS), []);
  return (
    <div className="tv-page">
      <div className="tv-center">
        <h1 className="tv-title">{t('error.page.title')}</h1>
        <p className="tv-text tv-muted">{t('tv.error.reloading')}</p>
      </div>
    </div>
  );
};
