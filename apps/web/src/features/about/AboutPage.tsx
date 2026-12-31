import { Navigate } from 'react-router';
import { BrandIcon } from '../../components/BrandIcon.tsx';
import { t } from '../../i18n/index.ts';
import { useBranding } from '../../lib/branding.ts';

export const APP_VERSION: string = import.meta.env.VITE_APP_VERSION ?? '0.0.0';

const SOURCE_URL = 'https://github.com/pithos-day/Kagami';

const CREDITS = [
  ['EPGStation', 'https://github.com/l3tnun/EPGStation', 'about.credits.epgstation'],
  ['Mirakurun', 'https://github.com/Chinachu/Mirakurun', 'about.credits.mirakurun'],
  ['NX-Jikkyo', 'https://nx-jikkyo.tsukumijima.net/', 'about.credits.nxJikkyo'],
] as const;

/** このアプリについて。名前・バージョン・使っているサービス。設定（APP_ABOUT=off）で出さなくできる */
export const AboutPage = () => {
  const { name, about } = useBranding();
  if (about === undefined) return null;
  if (!about) return <Navigate to="/" replace />;
  return (
    <section className="page">
      <div className="mb-4 flex items-center gap-3">
        <BrandIcon className="size-12" />
        <div>
          <h1 className="text-xl font-bold">{name}</h1>
          <p className="muted text-sm">
            {t('about.version')} {APP_VERSION}
          </p>
        </div>
      </div>
      <p>{t('about.description')}</p>
      {name !== 'Kagami' && <p className="muted mt-1 text-sm">{t('about.basedOn')}</p>}

      <h2 className="text-base font-bold">{t('about.source')}</h2>
      <p>
        <a href={SOURCE_URL} target="_blank" rel="noreferrer" className="text-primary">
          {SOURCE_URL}
        </a>
      </p>

      <h2 className="text-base font-bold">{t('about.credits')}</h2>
      <ul className="m-0 flex list-none flex-col gap-1 p-0">
        {CREDITS.map(([label, url, key]) => (
          <li key={label}>
            <a href={url} target="_blank" rel="noreferrer" className="text-primary">
              {label}
            </a>
            <span className="muted">　{t(key)}</span>
          </li>
        ))}
      </ul>

      <h2 className="text-base font-bold">{t('about.licenses')}</h2>
      <p>
        <a
          href="/THIRD_PARTY_NOTICES.txt"
          target="_blank"
          rel="noreferrer"
          className="text-primary"
        >
          {t('about.licenses.link')}
        </a>
      </p>
    </section>
  );
};
