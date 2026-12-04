import { Link } from 'react-router';
import { APP_VERSION } from '../features/about/AboutPage.tsx';
import { t } from '../i18n/index.ts';
import { useBranding } from '../lib/branding.ts';

/** ページの一番下。アプリ名・バージョンと「このアプリについて」へのリンク */
export const AppFooter = () => {
  const { name } = useBranding();
  return (
    <footer className="app-footer">
      <span className="font-semibold">{name}</span>
      <span>{t('footer.version', { version: APP_VERSION })}</span>
      <Link to="/about">{t('footer.about')}</Link>
    </footer>
  );
};
