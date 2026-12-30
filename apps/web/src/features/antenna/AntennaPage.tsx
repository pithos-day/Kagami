import { useQuery } from '@tanstack/react-query';
import { cn } from 'cn';
import { CircleCheck, RotateCw, TriangleAlert } from 'lucide-react';
import { type ReactNode, useEffect, useMemo, useState } from 'react';
import { useBroadcasting, useChannelNames, useChannels } from '../../api/epgstation/queries.ts';
import { type ReceptionSample, useReceptionSamples } from '../../api/kagami/liveThumbnails.ts';
import { useTunerUsage } from '../../api/kagami/tuner.ts';
import { SettingsPage, SettingsPanel } from '../../components/SettingsPanel.tsx';
import { t } from '../../i18n/index.ts';
import { physicalChannelIds } from '../../lib/channels.ts';
import { formatTime } from '../../lib/time.ts';
import { useNow } from '../../lib/useNow.ts';
import { ChannelLogo } from '../channels/ChannelLogo.tsx';
import { useTuners } from '../player/backend.ts';
import { LevelBars, LOADING, SignalBars, signalLevel } from '../player/SignalBars.tsx';
import type { Signal } from '../player/session.ts';
import { antennaBlockedReason } from './antennaBlocked.ts';
import { cnLevel } from './cnLevel.ts';
import { offAirUntil } from './offAir.ts';
import { receptionTable } from './receptionTable.ts';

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

/**
 * エラーの割合。fixed なら、桁が変わっても横にずれないよう数字の幅をそろえて右に寄せる（一覧の行）。
 * 左に寄せて大きく出すとき（後ろに何もない）は、幅をそろえると数字と % の間が空くのでそろえない
 */
const percent = (errors: number, packets: number, fixed = false) => (
  <>
    <span className={fixed ? 'inline-block w-[5ch] text-right' : undefined}>
      {packets > 0 ? ((errors / packets) * 100).toFixed(2) : '—'}
    </span>
    %
  </>
);

/**
 * アンテナ設定（管理者だけ）。チャンネルを選ぶと受信状況を測り続け、C/N（電波の余裕）と
 * エラー（実際に欠けたパケット。TEI を含む）を並べて出す。アンテナの向きを変えながら確かめる
 */
export const AntennaPage = () => {
  const channels = useChannels();
  const [selected, setSelected] = useState<number>();
  // 測ったチャンネルの最後の結果。ほかのチャンネルに切り替えても、一覧で比べられるように残す
  const [results, setResults] = useState(() => new Map<number, AntennaState>());

  const tuners = useTuners(5000);
  const tunerUsage = useTunerUsage();
  const list = useMemo(() => {
    // 電波は物理チャンネルごとに同じなので、BS/CS で同居している局は 1 つだけ出す
    const ids = physicalChannelIds(channels.data ?? []);
    return (channels.data ?? []).filter((c) => ids.has(c.id));
  }, [channels.data]);
  const channelNames = useChannelNames();
  const channelName = (id: number) => channelNames.get(id) ?? String(id);
  const blocked =
    selected === undefined
      ? undefined
      : antennaBlockedReason({
          tuners: tuners.data,
          usage: tunerUsage.data,
          channelId: selected,
          channelName,
          channelType: (id) => channels.data?.find((c) => c.id === id)?.channelType,
        });

  const measuring = selected !== undefined && blocked === undefined;
  const antenna = useQuery({
    queryKey: ['antenna', selected],
    enabled: measuring,
    queryFn: () => fetchAntenna(selected ?? 0),
    // 失敗したら測り直さない（放送休止中などは何度やっても同じなので、選局と失敗を繰り返さないように）。
    // 画面の「測り直す」で聞き直すと、transcoder が測り始め直す
    refetchInterval: (query) =>
      query.state.error || query.state.data?.status === 'error' ? false : POLL_MS,
    // 別のタブに移っても測り続ける（止めると transcoder が測定をやめてチューナーを返してしまう）
    refetchIntervalInBackground: true,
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
  const broadcasting = useBroadcasting();
  const now = useNow();
  const offAir = selected !== undefined ? offAirUntil(broadcasting.data, selected, now) : undefined;

  return (
    <SettingsPage title={t('antenna.title')}>
      <SettingsPanel title={t('antenna.channels')}>
        {selected !== undefined && (
          <Detail
            name={channelName(selected)}
            state={current}
            error={blocked ?? antenna.error?.message ?? current?.error}
            // チューナーが空いていないときは、空くまで測り直しても同じ
            onRetry={blocked === undefined ? () => void antenna.refetch() : undefined}
            offAirUntil={offAir}
            onStop={() => setSelected(undefined)}
          />
        )}

        {channels.isPending ? (
          <p className="muted">{t('common.loading')}</p>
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
                      className="h-7 shrink-0"
                    />
                    <span className="min-w-0 flex-1">
                      <span className="block truncate font-medium">{channel.name}</span>
                      <span className="block text-xs text-muted-foreground">
                        {channel.channelType} {channel.channel}
                      </span>
                    </span>
                    <span className="shrink-0 text-sm tabular-nums">
                      <RowStatus result={result} active={active} />
                    </span>
                  </button>
                </li>
              );
            })}
          </ul>
        )}
      </SettingsPanel>
      <ReceptionPanel channels={list} />
    </SettingsPage>
  );
};

/**
 * 放送中の番組のサムネイルを取るついでに測った受信状況を、チャンネルとチューナーの組ごとに並べる。
 * サムネイルはそのとき空いていたチューナーで取るので、列を見比べると、悪いのが局の電波なのかチューナーなのかが分かる。
 * まだ 1 回も測っていなければ（サムネイルを集めていないなど）出さない
 */
const ReceptionPanel = ({ channels }: { channels: readonly { id: number; name: string }[] }) => {
  const samples = useReceptionSamples().data;
  if (!samples || samples.length === 0) return null;
  const { tuners, rows } = receptionTable(samples, channels);
  // C/N を読める環境（tuner-signal がある）か。読めないなら、代わりにエラーの割合を出す
  const hasCN = samples.some((s) => s.cn !== undefined);
  return (
    <SettingsPanel title={t('antenna.reception')}>
      <div className="overflow-x-auto">
        <table className="w-full border-collapse text-sm tabular-nums">
          <thead>
            <tr className="text-xs text-muted-foreground">
              <th className="py-1 pr-3 text-left font-normal">{t('antenna.reception.channel')}</th>
              {tuners.map((tuner) => (
                <th key={tuner} className="px-2 py-1 text-right font-normal whitespace-nowrap">
                  {tuner}
                </th>
              ))}
            </tr>
          </thead>
          <tbody>
            {rows.map((row) => (
              <tr key={row.channelId} className="border-t">
                <td className="max-w-40 truncate py-1.5 pr-3">{row.name}</td>
                {row.cells.map((sample, i) => (
                  <td key={tuners[i]} className="px-2 py-1.5 text-right whitespace-nowrap">
                    {sample ? <ReceptionCell sample={sample} showErrors={!hasCN} /> : '—'}
                  </td>
                ))}
              </tr>
            ))}
          </tbody>
        </table>
      </div>
    </SettingsPanel>
  );
};

const TONE_TEXT = { good: '', warn: 'text-amber-500', bad: 'text-red-500', loading: '' } as const;

/**
 * 組ごとの 1 マス。C/N を、悪いときは色を付けて出す。重ねると測った時刻とエラーの割合が出る。
 * showErrors（C/N を読めない環境）なら、C/N の代わりにエラーの割合を出す
 */
const ReceptionCell = ({
  sample,
  showErrors,
}: {
  sample: ReceptionSample;
  showErrors: boolean;
}) => {
  const rate = sample.packets > 0 ? (sample.errors / sample.packets) * 100 : undefined;
  const title = [
    t('antenna.reception.at', { time: formatTime(sample.at) }),
    ...(rate === undefined ? [] : [t('antenna.reception.errors', { percent: rate.toFixed(2) })]),
  ].join('、');
  if (!sample.ok) {
    return (
      <span className="text-red-500" title={title}>
        {t('antenna.reception.failed')}
        {sample.cn !== undefined && `（${sample.cn.toFixed(1)} dB）`}
      </span>
    );
  }
  if (sample.cn !== undefined) {
    return (
      <span className={TONE_TEXT[cnLevel(sample.cn).tone]} title={title}>
        {sample.cn.toFixed(1)} dB
      </span>
    );
  }
  // そのときだけ C/N を読めなかった組は、受信できたことだけを示す
  if (!showErrors || rate === undefined) {
    return (
      <span className="text-muted-foreground" title={title}>
        {t('antenna.reception.ok')}
      </span>
    );
  }
  return (
    <span className={cn(rate > 0.1 && 'text-amber-500')} title={title}>
      {rate.toFixed(2)}%
    </span>
  );
};

/** C/N。まだ読めていなければ「— dB」。数字が出たり変わったりしても横にずれないよう、数字の幅をそろえる */
const cnText = (state: AntennaState) => (
  <>
    <span className="inline-block w-[4ch] text-right">
      {state.cn !== undefined ? state.cn.toFixed(1) : '—'}
    </span>{' '}
    dB
  </>
);

/** C/N を出す欄を作るか（C/N を読む先がない環境では、エラーだけを出す） */
const hasCN = (state: AntennaState) => state.cnStatus !== 'off';

/** C/N から決めたアンテナ。まだ読んでいなければプレイヤーの接続中と同じく灰色で点滅させ、読めなければ場所だけ取る */
const cnBars = (state: AntennaState) => {
  if (state.cn !== undefined) return <LevelBars level={cnLevel(state.cn)} />;
  if (state.cnStatus === 'pending') return <LevelBars level={LOADING} />;
  return (
    // 読めなくても、行の中で値の位置がずれないように場所だけ取る
    <span className="invisible">
      <LevelBars level={LOADING} />
    </span>
  );
};

/**
 * エラーのようすを表すアイコン。0 なら緑のチェック、出ていれば警告（少なければ黄、多ければ赤）。
 * まだパケットを受け取っていなければ、値の位置がずれないように場所だけ取る
 */
const ErrorIcon = ({ signal }: { signal: Signal }) => {
  if (signal.packets === 0) return <span className="inline-block size-4" />;
  if (signal.errors === 0) return <CircleCheck className="size-4 text-emerald-500" aria-hidden />;
  const bad = signalLevel(signal).tone === 'bad';
  return (
    <TriangleAlert className={cn('size-4', bad ? 'text-red-500' : 'text-amber-400')} aria-hidden />
  );
};

/** 一覧の 1 行の右側。測った値、測っている最中、まだ測っていない、のどれか */
const RowStatus = ({ result, active }: { result: AntennaState | undefined; active: boolean }) => {
  if (result?.status === 'receiving') return <RowValue state={result} />;
  if (active) {
    return (
      <span className="inline-flex items-center gap-2 text-muted-foreground">
        <LevelBars level={LOADING} />
        {t('antenna.measuring')}
      </span>
    );
  }
  return <span className="text-muted-foreground">{t('antenna.notMeasured')}</span>;
};

/** 一覧の行に出す値。C/N（とそれから決めたアンテナ）とエラーの割合を並べる */
const RowValue = ({ state }: { state: AntennaState }) => (
  <span className="inline-flex items-center gap-3">
    {hasCN(state) ? (
      <span className="inline-flex items-center gap-2">
        {cnBars(state)}
        C/N {cnText(state)}
      </span>
    ) : (
      <SignalBars signal={state.signal} />
    )}
    <span
      className={cn(
        'inline-flex items-center gap-2',
        state.signal.errors > 0 && 'text-destructive',
      )}
    >
      <ErrorIcon signal={state.signal} />
      <span>
        {t('antenna.errors')} {percent(state.signal.errors, state.signal.packets, true)}
      </span>
    </span>
  </span>
);

/** C/N の欄。読めていればアンテナと値、まだなら接続中のアンテナ、読めなければその理由 */
const CNBlock = ({ state }: { state: AntennaState }) =>
  state.cn !== undefined || state.cnStatus === 'pending' ? (
    <Big
      label={state.cn !== undefined ? cnLevel(state.cn).label : t('antenna.measuring')}
      bars={cnBars(state)}
    >
      {cnText(state)}
    </Big>
  ) : (
    <p className="muted m-0 self-center">{t('antenna.cn.unavailable')}</p>
  );

/** 大きく出す値。アンテナ（やアイコン）があれば左に添える */
const Big = ({
  label,
  bars,
  children,
}: {
  label: string;
  bars?: ReactNode;
  children: ReactNode;
}) => (
  <div className="flex flex-col gap-1">
    <div className="flex items-end gap-3">
      {bars && <span className="inline-flex scale-150 origin-bottom-left">{bars}</span>}
      <span className={cn('text-3xl font-bold tabular-nums', bars !== undefined && 'ml-3')}>
        {children}
      </span>
    </div>
    <span className="text-sm text-muted-foreground">{label}</span>
  </div>
);

/** 選んだチャンネルの受信状況。C/N とエラーを並べて大きく出し、ほかの値を下に添える */
const Detail = ({
  name,
  state,
  error,
  onRetry,
  offAirUntil,
  onStop,
}: {
  name: string;
  state: AntennaState | undefined;
  error: string | undefined;
  onRetry: (() => void) | undefined;
  /** 番組表で放送休止中なら、その終わりの時刻 */
  offAirUntil: number | undefined;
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
      {offAirUntil !== undefined && (
        <p className="m-0 text-sm text-amber-600 dark:text-amber-400">
          {t('antenna.offAir', { until: formatTime(offAirUntil) })}
        </p>
      )}
      <DetailBody receiving={receiving} error={error} onRetry={onRetry} />
    </div>
  );
};

/** 選んだチャンネルの受信状況の中身。測れなかった理由、選局中、受信している値のどれか */
const DetailBody = ({
  receiving,
  error,
  onRetry,
}: {
  receiving: AntennaState | undefined;
  error: string | undefined;
  onRetry: (() => void) | undefined;
}) => {
  if (error) {
    return (
      <div className="flex items-center gap-1">
        <p className="error m-0">{error}</p>
        {onRetry && (
          <button
            type="button"
            className="inline-flex shrink-0 rounded-full border-0 bg-transparent p-1.5 text-muted-foreground hover:bg-muted hover:text-foreground"
            aria-label={t('antenna.retry')}
            title={t('antenna.retry')}
            onClick={onRetry}
          >
            <RotateCw className="size-4" aria-hidden />
          </button>
        )}
      </div>
    );
  }
  if (!receiving) {
    return (
      <p className="muted m-0 inline-flex items-center gap-2">
        <LevelBars level={LOADING} />
        {t('antenna.tuning')}
      </p>
    );
  }
  return (
    <>
      <div className="grid grid-cols-2 gap-4">
        {hasCN(receiving) && <CNBlock state={receiving} />}
        <Big
          label={t('antenna.errors')}
          // C/N がなければ、アンテナはエラーから決める
          bars={
            hasCN(receiving) ? (
              <ErrorIcon signal={receiving.signal} />
            ) : (
              <SignalBars signal={receiving.signal} />
            )
          }
        >
          <span className={receiving.signal.errors > 0 ? 'text-destructive' : undefined}>
            {percent(receiving.signal.errors, receiving.signal.packets)}
          </span>
        </Big>
      </div>
      <dl className="m-0 grid grid-cols-2 gap-x-4 gap-y-1 text-sm sm:grid-cols-4">
        <Stat label={t('antenna.stat.tei')}>{receiving.signal.tei.toLocaleString()}</Stat>
      </dl>
      {!hasCN(receiving) && (
        <p className="m-0 text-xs text-muted-foreground">{t('antenna.cn.off')}</p>
      )}
      <p className="m-0 text-xs text-muted-foreground">
        {t('antenna.elapsed', { seconds: Math.floor(receiving.seconds) })}
      </p>
    </>
  );
};

const Stat = ({ label, children }: { label: string; children: ReactNode }) => (
  <div>
    <dt className="text-muted-foreground">{label}</dt>
    <dd className="m-0 font-medium tabular-nums">{children}</dd>
  </div>
);
