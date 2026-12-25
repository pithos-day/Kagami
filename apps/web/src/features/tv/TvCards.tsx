import { cn } from 'cn';
import { ChevronRight, Tv as TvIcon } from 'lucide-react';
import { Link } from 'react-router';
import { type Tv, useTvs } from '../../api/kagami/tvs.ts';
import { t } from '../../i18n/index.ts';
import { usePageVisible } from '../../lib/usePageVisible.ts';
import { useTvStatusLabel } from './RemotePage.tsx';

/** トップページに出す、登録した TV と状態。押すとリモコンのページへ移る。TV がなければ何も出さない */
export const TvCards = () => {
  // タブが隠れているあいだは SSE を切る（同じサイトへの接続の数には上限がある）
  const tvs = useTvs(usePageVisible());
  if (!tvs.data || tvs.data.length === 0) return null;
  return (
    // 暗黙の auto 列だと長い番組名（truncate）の幅まで列が広がり、スマホで画面からはみ出す
    <ul className="m-0 grid list-none grid-cols-[minmax(0,1fr)] gap-2 p-0 sm:grid-cols-2">
      {tvs.data.map((tv) => (
        <li key={tv.id}>
          <TvCard tv={tv} />
        </li>
      ))}
    </ul>
  );
};

const TvCard = ({ tv }: { tv: Tv }) => {
  const status = useTvStatusLabel(tv);
  return (
    <Link
      to={`/remote/${tv.id}`}
      className="flex items-center gap-3 rounded-lg border p-3 text-inherit no-underline hover:bg-accent"
      aria-label={t('tv.card.label', { name: tv.name })}
    >
      <TvIcon
        aria-hidden
        className={cn(
          'size-6 shrink-0',
          tv.connected && tv.power ? 'text-primary' : 'text-muted-foreground',
        )}
      />
      <div className="min-w-0 flex-1">
        <p className="truncate font-semibold">{tv.name}</p>
        <p className="truncate text-sm text-muted-foreground">{status}</p>
      </div>
      <span className="flex shrink-0 items-center text-sm text-muted-foreground">
        {t('tv.card.open')}
        <ChevronRight aria-hidden className="size-4" />
      </span>
    </Link>
  );
};
