import { ChevronRight, Tv as TvIcon } from 'lucide-react';
import { Link, useMatch } from 'react-router';
import { type Tv, useTvs } from '../../api/kagami/tvs.ts';
import { t } from '../../i18n/index.ts';
import { tvsOn } from '../../lib/tvRemote.ts';
import { NARROW_QUERY } from '../../lib/useHideOnScroll.ts';
import { useMediaQuery } from '../../lib/useMediaQuery.ts';
import { usePageVisible } from '../../lib/usePageVisible.ts';
import { useTvStatusLabel } from './RemotePage.tsx';

/**
 * TV がついているあいだ、スマホの画面の下に出し続けるバー。押すとリモコンのページへ移る。
 * リモコンのページでは出さない
 */
export const TvRemoteBar = () => {
  const narrow = useMediaQuery(NARROW_QUERY);
  const onRemote = useMatch('/remote/:tvId?') !== null;
  // 出さない画面では TV の状態も受け取らない
  return narrow && !onRemote ? <TvOnBar /> : null;
};

const TvOnBar = () => {
  // タブが隠れているあいだは SSE を切る（トップページの TvCards と同じ）
  const tvs = useTvs(usePageVisible());
  const [first, ...others] = tvsOn(tvs.data ?? []);
  return first ? <BarLink tv={first} others={others.length} /> : null;
};

/** 2 台以上ついているときは 1 台目を開く。ほかの TV にはリモコンのページのタブで切り替える */
const BarLink = ({ tv, others }: { tv: Tv; others: number }) => {
  const status = useTvStatusLabel(tv);
  return (
    <Link
      to={`/remote/${tv.id}`}
      className="tv-remote-bar"
      aria-label={t('tv.bar.label', { name: tv.name })}
    >
      <TvIcon aria-hidden className="size-5 shrink-0 text-primary" />
      <div className="min-w-0 flex-1 leading-tight">
        <p className="truncate text-sm font-semibold">
          {others > 0 ? t('tv.bar.others', { name: tv.name, count: others }) : tv.name}
        </p>
        <p className="truncate text-xs text-muted-foreground">{status}</p>
      </div>
      <span className="flex shrink-0 items-center text-sm font-semibold text-primary">
        {t('tv.bar.open')}
        <ChevronRight aria-hidden className="size-4" />
      </span>
    </Link>
  );
};
