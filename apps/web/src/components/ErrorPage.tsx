import type { ReactNode } from 'react';
import { useRouteError } from 'react-router';
import { t } from '../i18n/index.ts';
import { Button } from './ui/button.tsx';

/** 画面を描いている途中でエラーになったときに、その画面の代わりに出す（router の errorElement） */
export const ErrorPage = () => {
  const error = useRouteError();
  return (
    <MessagePage title={t('error.page.title')} description={t('error.page.description')}>
      <p className="muted max-w-full break-words text-xs">
        {error instanceof Error ? error.message : String(error)}
      </p>
      <div className="flex gap-2">
        <Button size="lg" onClick={() => window.location.reload()}>
          {t('common.reload')}
        </Button>
        <HomeButton />
      </div>
    </MessagePage>
  );
};

/** ない URL を開いたとき */
export const NotFoundPage = () => (
  <MessagePage title={t('error.notFound.title')} description={t('error.notFound.description')}>
    <HomeButton />
  </MessagePage>
);

/** 画面の状態が壊れていても戻れるよう、Link ではなくページごと読み込み直す */
const HomeButton = () => (
  <Button asChild size="lg" variant="outline">
    <a href="/">{t('error.page.home')}</a>
  </Button>
);

const MessagePage = ({
  title,
  description,
  children,
}: {
  title: string;
  description: string;
  children: ReactNode;
}) => (
  <section className="page flex flex-col items-center gap-4 py-16 text-center">
    <h1 className="text-xl font-bold">{title}</h1>
    <p>{description}</p>
    {children}
  </section>
);
