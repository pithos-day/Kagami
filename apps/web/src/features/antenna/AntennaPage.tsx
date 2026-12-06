import { useQuery } from '@tanstack/react-query';
import { cn } from 'cn';
import { type ReactNode, useEffect, useMemo, useState } from 'react';
import { useChannels } from '../../api/epgstation/queries.ts';
import { useTunerStatus } from '../../api/kagami/auth.ts';
import { SettingsPage, SettingsPanel } from '../../components/SettingsPanel.tsx';
import { t } from '../../i18n/index.ts';
import { mainChannelIds } from '../../lib/channels.ts';
import { ChannelLogo } from '../channels/ChannelLogo.tsx';
import { useTuners } from '../player/backend.ts';
import { LevelBars, SignalBars } from '../player/SignalBars.tsx';
import type { Signal } from '../player/session.ts';
import { antennaBlockedReason } from './antennaBlocked.ts';
import { cnLevel } from './cnLevel.ts';

/** transcoder が返す、測っているチャンネルの受信状況 */
type AntennaState = {
  channelId: number;
  status: 'tuning' | 'receiving' | 'error';
  error?: string;
  seconds: number;
  /** 直近 10 秒。errors は欠けと TEI をまとめた数（TEI で捨てられたパケットは packets にも入る） */
  signal: Signal & { tei: number };
  /** 受信を始めてからの合計 */
  total: { packets: number; errors: number; tei: number };
  /** チューナーの C/N（dB）。cnStatus が ok のときだけ */
  cn?: number;
  /** off: C/N を読む先（tuner-signal）が設定されていない / pending: まだ読みに行っていない / unavailable: このチューナーの値が読めない */
  cnStatus: 'off' | 'ok' | 'pending' | 'unavailable';
};

/** signal: 受信強度（C/N） / errors: エラー（パケットの欠けと TEI） */
type Metric = 'signal' | 'errors';

const POLL_MS = 1000;

const fetchAntenna = async (channelId: number): Promise<AntennaState> => {
  const response = await fetch(`/api/play/antenna/${channelId}`);
  const body = (await response.json().catch(() => ({}))) as Partial<AntennaState> & {
    error?: string;
  };
  if (!response.ok) throw new Error(body.error ?? `transcoder: ${response.status}`);
  return body as AntennaState;
};

/** ページを離れたら、チューナーを返すために測るのをやめる */
const stopAntenna = (channelId: number) => {
  void fetch(`/api/play/antenna/${channelId}`, { method: 'DELETE', keepalive: true }).catch(
    () => {},
  );
};

const percent = (errors: number, packets: number) =>
  packets > 0 ? `${((errors / packets) * 100).toFixed(2)}%` : '—';

/**
 * アンテナ設定（管理者だけ）。チャンネルを選ぶと受信状況を測り続け、受信強度（パケットの欠けの割合）と
 * TEI（チューナーが誤りを直せなかったパケットの数）を切り替えて見られる。アンテナの向きを変えながら確かめる
 */
export const AntennaPage = () => {
  const channels = useChannels();
  const [metric, setMetric] = useState<Metric>('signal');
  const [selected, setSelected] = useState<number>();
  // 測ったチャンネルの最後の結果。ほかのチャンネルに切り替えても、一覧で比べられるように残す
  const [results, setResults] = useState(() => new Map<number, AntennaState>());

  const tuners = useTuners(5000);
  const use = useTunerStatus();
  const list = useMemo(() => {
    const main = mainChannelIds(channels.data ?? []);
    return (channels.data ?? []).filter((c) => main.has(c.id));
  }, [channels.data]);
  const channelName = (id: number) => channels.data?.find((c) => c.id === id)?.name ?? String(id);
  const blocked =
    selected === undefined
      ? undefined
      : antennaBlockedReason({
          tuners: tuners.data,
          use: use.data,
          channelId: selected,
          channelName,
        });

  const measuring = selected !== undefined && blocked === undefined;
  const antenna = useQuery({
    queryKey: ['antenna', selected],
    enabled: measuring,
    queryFn: () => fetchAntenna(selected ?? 0),
    refetchInterval: POLL_MS,
    gcTime: 0,
    retry: false,
  });

  useEffect(() => {
    const data = antenna.data;
    if (data) setResults((prev) => new Map(prev).set(data.channelId, data));
  }, [antenna.data]);

  // 別のチャンネルを選んだときと、ページを閉じたときにやめる
  useEffect(() => {
    if (selected === undefined) return;
    const stop = () => stopAntenna(selected);
    window.addEventListener('pagehide', stop);
    return () => {
      window.removeEventListener('pagehide', stop);
      stop();
    };
  }, [selected]);

  const current = selected !== undefined ? results.get(selected) : undefined;

  return (
    <SettingsPage title={t('antenna.title')} description={t('antenna.description')}>
      <SettingsPanel title={t('antenna.channels')} description={t('antenna.channels.description')}>
        <div className="inline-flex gap-1 self-start rounded-lg bg-muted p-1" role="radiogroup">
          {(
            [
              ['signal', 'antenna.metric.signal'],
              ['errors', 'antenna.metric.errors'],
            ] as const
          ).map(([value, key]) => (
            // biome-ignore lint/a11y/useSemanticElements: 見た目をタブのようにそろえるため button を使う
            <button
              key={value}
              type="button"
              role="radio"
              aria-checked={metric === value}
              className={cn(
                'rounded-md border-0 px-3 py-1 text-sm font-medium',
                metric === value
                  ? 'bg-background text-foreground shadow-sm'
                  : 'bg-transparent text-muted-foreground hover:text-foreground',
              )}
              onClick={() => setMetric(value)}
            >
              {t(key)}
            </button>
          ))}
        </div>

        {selected !== undefined && (
          <Detail
            name={channelName(selected)}
            metric={metric}
            state={current?.channelId === selected ? current : undefined}
            error={blocked ?? antenna.error?.message ?? current?.error}
            onStop={() => setSelected(undefined)}
          />
        )}

        {channels.isPending ? (
          <p className="muted">読み込み中…</p>
        ) : (
          <ul className="m-0 flex list-none flex-col gap-1 p-0">
            {list.map((channel) => {
              const result = results.get(channel.id);
              const active = channel.id === selected;
              return (
                <li key={channel.id}>
                  <button
                    type="button"
                    aria-pressed={active}
                    className={cn(
                      'flex w-full items-center gap-3 rounded-lg border bg-transparent px-3 py-2 text-left text-inherit',
                      active ? 'border-primary bg-primary/5' : 'hover:bg-muted',
                    )}
                    onClick={() => setSelected(active ? undefined : channel.id)}
                  >
                    <ChannelLogo
                      channelId={channel.id}
                      name={channel.name}
                      hasLogo={channel.hasLogoData}
                      className="h-7 w-12 shrink-0"
                    />
                    <span className="min-w-0 flex-1">
                      <span className="block truncate font-medium">{channel.name}</span>
                      <span className="block text-xs text-muted-foreground">
                        {channel.channelType} {channel.channel}
                      </span>
                    </span>
                    <span className="shrink-0 text-sm tabular-nums">
                      {result?.status === 'receiving' ? (
                        <MetricValue metric={metric} state={result} />
                      ) : active ? (
                        <span className="text-muted-foreground">{t('antenna.measuring')}</span>
                      ) : (
                        <span className="text-muted-foreground">{t('antenna.notMeasured')}</span>
                      )}
                    </span>
                  </button>
                </li>
              );
            })}
          </ul>
        )}
      </SettingsPanel>
    </SettingsPage>
  );
};

const cnText = (state: AntennaState) =>
  state.cn !== undefined ? `${state.cn.toFixed(1)} dB` : '—';

/** C/N が出せないときの理由 */
const cnUnavailableText = (state: AntennaState) =>
  state.cnStatus === 'off' ? t('antenna.cn.off') : t('antenna.cn.unavailable');

/**
 * 実際に出す指標。C/N を読む先（tuner-signal）がない環境では、受信強度もパケットのエラーで表す
 * （C/N がなくても、これまでどおりアンテナの調整に使えるように）
 */
const shownMetric = (metric: Metric, state: AntennaState): Metric =>
  state.cnStatus === 'off' ? 'errors' : metric;

/** 一覧に出す、選んだ指標の値 */
const MetricValue = ({ metric, state }: { metric: Metric; state: AntennaState }) =>
  shownMetric(metric, state) === 'signal' ? (
    state.cn !== undefined ? (
      <span className="inline-flex items-center gap-2">
        <LevelBars level={cnLevel(state.cn)} />
        {cnText(state)}
      </span>
    ) : (
      <span className="text-muted-foreground">C/N —</span>
    )
  ) : (
    <span className="inline-flex items-center gap-2">
      <SignalBars signal={state.signal} />
      {percent(state.signal.errors, state.signal.packets)}
    </span>
  );

/** 選んだチャンネルの受信状況。選んだ指標を大きく出し、ほかの値を下に添える */
const Detail = ({
  name,
  metric,
  state,
  error,
  onStop,
}: {
  name: string;
  metric: Metric;
  state: AntennaState | undefined;
  error: string | undefined;
  onStop: () => void;
}) => {
  const receiving = state?.status === 'receiving' ? state : undefined;
  return (
    <div className="flex flex-col gap-3 rounded-lg border p-4" aria-live="polite">
      <div className="flex items-center gap-2">
        <span className="font-semibold">{name}</span>
        <span className="flex-1" />
        <button type="button" className="text-sm" onClick={onStop}>
          {t('antenna.stop')}
        </button>
      </div>
      {error ? (
        <p className="error m-0">{error}</p>
      ) : !receiving ? (
        <p className="muted m-0">{t('antenna.tuning')}</p>
      ) : (
        <>
          <div className="flex items-end gap-4">
            {shownMetric(metric, receiving) === 'signal' ? (
              receiving.cn !== undefined ? (
                <>
                  <span className="inline-flex scale-150 origin-bottom-left">
                    <LevelBars level={cnLevel(receiving.cn)} />
                  </span>
                  <span className="ml-4 text-3xl font-bold tabular-nums">{cnText(receiving)}</span>
                  <span className="text-sm text-muted-foreground">
                    {cnLevel(receiving.cn).label}
                  </span>
                </>
              ) : receiving.cnStatus === 'pending' ? (
                <p className="muted m-0">{t('antenna.measuring')}</p>
              ) : (
                <p className="muted m-0">{cnUnavailableText(receiving)}</p>
              )
            ) : (
              <>
                <span className="inline-flex scale-150 origin-bottom-left">
                  <SignalBars signal={receiving.signal} />
                </span>
                <span
                  className={cn(
                    'ml-4 text-3xl font-bold tabular-nums',
                    receiving.signal.errors > 0 && 'text-destructive',
                  )}
                >
                  {percent(receiving.signal.errors, receiving.signal.packets)}
                </span>
                <span className="text-sm text-muted-foreground">{t('antenna.errors.window')}</span>
              </>
            )}
          </div>
          <dl className="m-0 grid grid-cols-2 gap-x-4 gap-y-1 text-sm sm:grid-cols-4">
            <Stat label={t('antenna.stat.cn')}>{cnText(receiving)}</Stat>
            <Stat label={t('antenna.stat.errors')}>
              {percent(receiving.signal.errors, receiving.signal.packets)}
            </Stat>
            <Stat label={t('antenna.stat.totalErrors')}>
              {percent(receiving.total.errors, receiving.total.packets)}
            </Stat>
            <Stat label={t('antenna.stat.tei')}>{receiving.signal.tei.toLocaleString()}</Stat>
          </dl>
          {metric === 'signal' && receiving.cnStatus === 'off' && (
            <p className="m-0 text-xs text-muted-foreground">{t('antenna.cn.off')}</p>
          )}
          <p className="m-0 text-xs text-muted-foreground">
            {t('antenna.elapsed', { seconds: Math.floor(receiving.seconds) })}
          </p>
        </>
      )}
    </div>
  );
};

const Stat = ({ label, children }: { label: string; children: ReactNode }) => (
  <div>
    <dt className="text-muted-foreground">{label}</dt>
    <dd className="m-0 font-medium tabular-nums">{children}</dd>
  </div>
);
