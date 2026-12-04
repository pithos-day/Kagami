import { Link } from 'react-router';
import { APP_VERSION } from '../features/about/AboutPage.tsx';
import { t } from '../i18n/index.ts';
import { useBranding } from '../lib/branding.ts';

/** ページの一番下。アプリ名（「このアプリについて」へのリンク）とバージョン */
export const AppFooter = () => {
  const { name, about } = useBranding();
  return (
    <footer className="app-footer">
      {about ? (
        <Link to="/about" className="font-semibold">
          {name}
        </Link>
      ) : (
        <span className="font-semibold">{name}</span>
      )}
      <span>{t('footer.version', { version: APP_VERSION })}</span>
    </footer>
  );
};
