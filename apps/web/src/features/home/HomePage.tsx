import { Volume2, VolumeX } from 'lucide-react';
import { useEffect, useMemo, useState } from 'react';
import { Link } from 'react-router';
import { useBroadcasting, useChannels } from '../../api/epgstation/queries.ts';
import { useHomeChannel } from '../../api/kagami/home.ts';
import { type MessageKey, t } from '../../i18n/index.ts';
import { formatRange } from '../../lib/time.ts';
import { usePageVisible } from '../../lib/usePageVisible.ts';
import { ChannelLogo } from '../channels/ChannelLogo.tsx';
import { OnAirList } from '../channels/OnAirList.tsx';
import { useChannelFilter } from '../channels/useChannelFilter.ts';
import { useQualities } from '../player/backend.ts';
import { SessionPlayer } from '../player/SessionPlayer.tsx';
import { TvCards } from '../tv/TvCards.tsx';
import { RecentRecorded } from './RecentRecorded.tsx';
import { UpcomingReservesSection } from './UpcomingReserves.tsx';

/** 失敗したら（チューナーが使用中など）この間隔でやり直す */
const RETRY_MS = 10 * 1000;

const REASON_LABEL = {
  viewing: 'home.reason.viewing',
  recording: 'home.reason.recording',
  last: 'home.reason.last',
  default: undefined,
  none: undefined,
} as const satisfies Record<string, MessageKey | undefined>;

/**
 * トップページ。いま見られている（録画されている）チャンネルを音を消して流し、その下に録画を並べる。
 * 広い画面では右側に放送中の番組を出す
 */
export const HomePage = () => (
  <section className="mx-auto grid max-w-[110rem] gap-6 p-4 xl:grid-cols-[minmax(0,1fr)_29rem]">
    <div className="flex min-w-0 flex-col gap-6">
      <HomeHero />
      {/* テレビにつないだ視聴用ページの状態。押すとスマホから操作するページへ移る */}
      <TvCards />
      {/* 狭い画面では、プレーヤーの下に放送中の番組を出す（ここから視聴画面へ移る） */}
      <div className="xl:hidden">
        <h2 className="mb-2 text-lg font-bold">{t('live.onAir')}</h2>
        <OnAirList />
      </div>
      <div>
        <div className="mb-2 flex items-baseline justify-between">
          <h2 className="text-lg font-bold">{t('nav.recorded')}</h2>
          <Link to="/recorded" className="text-sm">
            {t('common.seeAll')}
          </Link>
        </div>
        <RecentRecorded />
      </div>
    </div>
    <aside className="hidden min-w-0 flex-col gap-6 xl:flex">
      <div>
        <h2 className="mb-2 text-lg font-bold">{t('live.onAir')}</h2>
        <OnAirList />
      </div>
      <UpcomingReservesSection />
    </aside>
  </section>
);

const HomeHero = () => {
  const home = useHomeChannel();
  const channels = useChannels();
  const broadcasting = useBroadcasting();
  const { isMain, isShown } = useChannelFilter();
  const qualities = useQualities();
  const visible = usePageVisible();
  const [muted, setMuted] = useState(true);
  const [retry, setRetry] = useState(0);
  const [failed, setFailed] = useState(false);

  // だれも見ていない・録画もない・まだ一度も見られていないときは、最初の本チャンネルを流す
  const fallback = useMemo(
    () => channels.data?.find((c) => c.type === 1 && isMain(c.id) && isShown(c.id))?.id,
    [channels.data, isMain, isShown],
  );
  const channelId = home.data && home.data.channelId > 0 ? home.data.channelId : fallback;
  const channel = channels.data?.find((c) => c.id === channelId);
  const program = broadcasting.data?.find((s) => s.channel.id === channelId)?.programs[0];
  const quality = qualities.defaultName;

  // チャンネルが変わったら、失敗の記録を消してすぐに始める
  // biome-ignore lint/correctness/useExhaustiveDependencies: チャンネルが変わったときだけ
  useEffect(() => {
    setFailed(false);
  }, [channelId]);

  useEffect(() => {
    if (!failed) return;
    const id = setTimeout(() => {
      setFailed(false);
      setRetry((n) => n + 1);
    }, RETRY_MS);
    return () => clearTimeout(id);
  }, [failed]);

  const reasonLabel = home.data && REASON_LABEL[home.data.reason];
  const liveLink = channelId !== undefined ? `/live/${channelId}` : '/live';

  return (
    <div className="grid gap-4 md:grid-cols-[minmax(0,2fr)_minmax(16rem,1fr)]">
      <div className="relative">
        {channelId !== undefined && quality !== undefined && visible ? (
          <SessionPlayer
            key={`${channelId}:${retry}`}
            source={{ kind: 'live', channelId, audio: 'main', ambient: true }}
            sourceKey={`home:${channelId}:${retry}`}
            quality={quality}
            muted={muted}
            onError={() => setFailed(true)}
          />
        ) : (
          <div className="player">
            <div className="player-placeholder" />
          </div>
        )}
        {/* 音ありの自動再生はブラウザに止められるので、音を消して流し、押したら音を出す */}
        <button
          type="button"
          className="absolute inset-0 flex items-end justify-start border-0 bg-transparent p-3"
          aria-label={muted ? t('home.unmute') : t('home.mute')}
          onClick={() => setMuted(!muted)}
        >
          <span className="inline-flex items-center gap-1.5 rounded-full bg-black/60 px-3 py-1.5 text-sm text-white">
            {muted ? <VolumeX className="size-4" /> : <Volume2 className="size-4" />}
            {muted ? t('home.unmute.tap') : t('home.mute')}
          </span>
        </button>
      </div>

      <div className="flex min-w-0 flex-col gap-3">
        {reasonLabel && <span className="badge self-start">{t(reasonLabel)}</span>}
        {channel && (
          <Link to={liveLink} className="flex items-center gap-3 text-inherit no-underline">
            <ChannelLogo channelId={channel.id} name={channel.name} hasLogo={channel.hasLogoData} />
            <span className="font-semibold">{channel.name}</span>
          </Link>
        )}
        {program && (
          <>
            <Link
              to={liveLink}
              className="text-xl font-bold leading-snug text-inherit no-underline hover:underline"
            >
              {program.name}
            </Link>
            <p className="text-sm text-muted-foreground">
              {formatRange(program.startAt, program.endAt)}
            </p>
            {program.description && (
              <p className="line-clamp-6 text-sm whitespace-pre-wrap">{program.description}</p>
            )}
          </>
        )}
      </div>
    </div>
  );
};
