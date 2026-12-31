import { t } from '../i18n/index.ts';
import { clearLoadFailure, useLoadFailure } from '../lib/loadFailure.ts';
import { Button } from './ui/button.tsx';

/** 開いている間に Kagami が更新されたときなど、ファイルを読み込めなかったことを画面の下に出す */
export const LoadFailureNotice = () => {
  const failure = useLoadFailure();
  if (!failure) return null;
  return (
    <div
      role="alert"
      className="fixed bottom-[calc(1rem+var(--tv-remote-bar-height,0px))] left-1/2 z-50 flex w-[min(34rem,calc(100%-2rem))] -translate-x-1/2 flex-wrap items-center justify-end gap-2 rounded-lg border border-border bg-popover px-4 py-3 text-popover-foreground text-sm shadow-lg"
    >
      <span className="min-w-48 flex-1">
        {failure === 'updated' ? t('load.updated') : t('load.failed')}
      </span>
      <span className="flex gap-2">
        <Button variant="ghost" onClick={clearLoadFailure}>
          {t('common.close')}
        </Button>
        <Button onClick={() => window.location.reload()}>{t('common.reload')}</Button>
      </span>
    </div>
  );
};
