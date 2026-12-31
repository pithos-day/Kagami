import { Palette, Plus, Power } from 'lucide-react';
import { useEffect, useRef, useState } from 'react';
import { Link, useNavigate, useParams } from 'react-router';
import { useBroadcasting, useChannels, useRecorded } from '../../api/epgstation/queries.ts';
import {
  type Tv,
  type TvControl,
  useControlTv,
  useDeleteTv,
  useRegisterTv,
  useRenameTv,
  useTvs,
} from '../../api/kagami/tvs.ts';
import { ConfirmDialog } from '../../components/ConfirmDialog.tsx';
import { EditableTitle } from '../../components/EditableTitle.tsx';
import { Button } from '../../components/ui/button.tsx';
import { Input } from '../../components/ui/input.tsx';
import { WarningNotice } from '../../components/WarningNotice.tsx';
import { t } from '../../i18n/index.ts';
import {
  channelControl,
  dropPending,
  type PendingSettings,
  pendingSettings,
  powerUnavailableReason,
  qualityControl,
  remoteUnavailableReason,
  settlePending,
  tvAudio,
  tvRemoteState,
  tvStreamChoices,
} from '../../lib/tvRemote.ts';
import { useStoredFlag } from '../../lib/useStoredFlag.ts';
import { useIsAdmin } from '../auth/currentUser.ts';
import { OnAirList } from '../channels/OnAirList.tsx';
import { DataRemote } from '../datacast/DataRemote.tsx';
import { CommentList } from '../jikkyo/CommentList.tsx';
import { useJikkyo } from '../jikkyo/useJikkyo.ts';
import { useLiveCommentFeed } from '../jikkyo/useLiveCommentFeed.ts';
import type { PlaybackHandle } from '../player/playbackHandle.tsx';
import { SignalBars } from '../player/SignalBars.tsx';
import { TvControlBar, useTvPlayback } from './TvControlBar.tsx';
import { TvPreview } from './TvPreview.tsx';
import { useTvCmDetection } from './tvPreferences.ts';
import { useTvCm } from './useTvCm.ts';
import { useTvQuality } from './useTvStream.ts';

/**
 * スマホから TV を操作するページ。電源、チャンネル、音量、字幕と実況コメントの表示を変える。
 * 管理者は TV の登録（TV の画面に出ているコードを入れる）、名前の変更、登録の削除もここで行う
 */
export const RemotePage = () => {
  const params = useParams();
  const navigate = useNavigate();
  const tvs = useTvs();
  const isAdmin = useIsAdmin();
  const [registering, setRegistering] = useState(false);

  if (tvs.error) return <p className="error p-4">{tvs.error.message}</p>;
  if (!tvs.data) return <p className="muted p-4">{t('common.loading')}</p>;

  const selected = tvs.data.find((tv) => tv.id === params.tvId) ?? tvs.data[0];

  return (
    <section className="mx-auto flex max-w-3xl flex-col gap-6 p-4">
      <h1 className="text-xl font-bold">{t('tv.remote.title')}</h1>
      {tvs.data.length === 0 && (
        <p className="text-muted-foreground">
          {t('tv.remote.empty', { url: `${window.location.origin}/tv` })}
        </p>
      )}
      {/* TV の切り替え。管理者には、右端に TV を登録する「＋」を出す */}
      {(tvs.data.length > 1 || isAdmin) && (
        <div className="flex flex-wrap items-center gap-2">
          {tvs.data.length > 1 && (
            <div className="contents" role="tablist">
              {tvs.data.map((tv) => (
                <Button
                  key={tv.id}
                  role="tab"
                  aria-selected={tv.id === selected?.id}
                  variant={tv.id === selected?.id ? 'default' : 'outline'}
                  size="sm"
                  onClick={() => navigate(`/remote/${tv.id}`, { replace: true })}
                >
                  {tv.name}
                </Button>
              ))}
            </div>
          )}
          {isAdmin && (
            <Button
              variant="outline"
              size="icon-sm"
              aria-label={t('tv.register.title')}
              title={t('tv.register.title')}
              onClick={() => setRegistering(true)}
            >
              <Plus aria-hidden />
            </Button>
          )}
        </div>
      )}
      {selected && <TvRemote key={selected.id} tv={selected} receivedAt={tvs.dataUpdatedAt} />}
      {isAdmin && selected && (
        <div className="flex flex-col gap-4 border-t pt-4">
          {/* TV を切り替えたら、削除の確認も閉じる */}
          <TvAdmin key={selected.id} tv={selected} />
        </div>
      )}
      {registering && (
        <RegisterTvDialog
          onRegistered={(tv) => {
            setRegistering(false);
            navigate(`/remote/${tv.id}`, { replace: true });
          }}
          onCancel={() => setRegistering(false)}
        />
      )}
    </section>
  );
};

/** TV の状態の説明（だれが何を見ているか、オフか、つながっていないか） */
export const useTvStatusLabel = (tv: Tv) => {
  const channels = useChannels();
  if (!tv.connected) return t('tv.status.offline');
  if (!tv.power) return t('tv.status.off');
  if (tv.recorded) {
    const title = tv.recorded.name;
    return tv.operator
      ? t('tv.status.watchingRecorded', { name: tv.operator.displayName, title })
      : t('tv.status.recorded', { title });
  }
  const channel = channels.data?.find((c) => c.id === tv.channelId)?.name ?? '';
  return tv.operator
    ? t('tv.status.watching', { name: tv.operator.displayName, channel })
    : t('tv.status.on', { channel });
};

/** receivedAt は TV の状態を受け取った時刻（再生バーの位置を見積もる） */
const TvRemote = ({ tv, receivedAt }: { tv: Tv; receivedAt: number }) => {
  const control = useControlTv();
  const status = useTvStatusLabel(tv);
  const unavailable = remoteUnavailableReason(tv);
  // 送っているあいだも押せるままにする（押せなくすると、そのたびに操作部が薄くなってちらつく）
  const disabled = unavailable !== undefined;
  // 音量・字幕・実況コメントは押した時点で表示を変え、TV の状態が届いたら合わせる。失敗したら戻す
  const [pending, setPending] = useState<PendingSettings>({});
  useEffect(() => setPending((p) => settlePending(p, tv.settings)), [tv.settings]);
  const send = (c: TvControl) => {
    const patch = pendingSettings(c);
    if (Object.keys(patch).length > 0) setPending((p) => ({ ...p, ...patch }));
    control.mutate(
      { id: tv.id, control: c },
      { onError: () => setPending((p) => dropPending(p, patch)) },
    );
  };
  const shown: Tv = { ...tv, settings: { ...tv.settings, ...pending } };
  const broadcasting = useBroadcasting();
  const program = broadcasting.data?.find((s) => s.channel.id === tv.channelId)?.programs[0];
  // 手元に TV と同じ場面の映像を出すか（このブラウザに覚える）
  const [preview, setPreview] = useStoredFlag('kagami.tv.preview');
  // TV の「CM 検出」。オフなら CM の区間を頼まず、再生バーの印と「CM をスキップ」も出さない
  const cmDetection = useTvCmDetection(tv);
  const cm = useTvCm(tv, cmDetection.value);
  // 音声と画質は、流しているもので選べるものだけを設定メニューに出す
  const recordedInfo = useRecorded(tv.recorded?.id ?? 0, tv.recorded !== undefined);
  const choices = tvStreamChoices(
    tv,
    recordedInfo.data?.videoFiles?.find((f) => f.id === tv.recorded?.videoFileId)?.type,
  );
  const quality = useTvQuality(tv);

  return (
    <div className="flex flex-col gap-4">
      <div className="flex items-center gap-3">
        <div className="min-w-0 flex-1">
          <TvName tv={tv} />
          <p className="text-sm text-muted-foreground">{status}</p>
        </div>
        <Button
          asChild
          variant="ghost"
          size="icon-lg"
          aria-label={t('tv.remote.appearance')}
          title={t('tv.remote.appearance')}
        >
          <Link to={`/remote/${tv.id}/appearance`}>
            <Palette aria-hidden />
          </Link>
        </Button>
        {/* TV で受信しているチャンネルの受信状況（プレイヤーと同じアンテナ） */}
        {tv.power && tv.playback && (
          <div className="shrink-0">
            <SignalBars signal={tv.playback.signal} />
          </div>
        )}
        <Button
          size="lg"
          variant={tv.power ? 'outline' : 'default'}
          disabled={powerUnavailableReason(tv) !== undefined || control.isPending}
          onClick={() => send({ power: !tv.power })}
        >
          <Power aria-hidden />
          {tv.power ? t('tv.remote.powerOff') : t('tv.remote.powerOn')}
        </Button>
      </div>

      {unavailable && <WarningNotice role="status">{unavailable}</WarningNotice>}
      {tv.notice && (
        <p role="status" className="rounded-md border px-3 py-2 text-sm">
          {tv.notice}
        </p>
      )}
      {tv.power && tv.playback?.status === 'error' && (
        <p role="alert" className="error text-sm">
          {t('tv.remote.playbackError', { error: tv.playback.error ?? '' })}
        </p>
      )}
      {tv.power && tv.playback?.status === 'stalled' && (
        <WarningNotice role="status">
          {tv.recorded ? t('tv.remote.recordedStalled') : t('tv.remote.stalled')}
        </WarningNotice>
      )}
      {/* 録画を流しているあいだは、ライブへの戻り方を出す（チャンネルを選ぶとライブに戻る） */}
      {tv.power && tv.recorded && (
        <p role="status" className="rounded-md border px-3 py-2 text-sm">
          {tv.playback?.recordedId === tv.recorded.id && tv.playback.status === 'ended'
            ? t('tv.remote.recordedEnded', { title: tv.recorded.name })
            : t('tv.remote.recordedPlaying', { title: tv.recorded.name })}
        </p>
      )}
      {control.error && (
        <p role="alert" className="error text-sm">
          {control.error.message}
        </p>
      )}
      {cmDetection.error && (
        <p role="alert" className="error text-sm">
          {cmDetection.error}
        </p>
      )}

      {/* プレイヤーと同じ操作部。ライブのタイムシフトも録画も、同じ操作で動かす */}
      <TvControlBar
        tv={shown}
        receivedAt={receivedAt}
        disabled={disabled}
        programStart={tv.recorded ? undefined : program?.startAt}
        send={send}
        preview={{ on: preview, onToggle: () => setPreview(!preview) }}
        cm={cm}
        cmDetection={cmDetection}
        audio={
          choices.audio
            ? { value: tvAudio(tv.settings), onChange: (audio) => send({ audio }) }
            : undefined
        }
        quality={
          choices.quality && quality.value !== undefined
            ? {
                names: quality.names,
                value: quality.value,
                onChange: (name) => send(qualityControl(name, quality.defaultName)),
              }
            : undefined
        }
      >
        {(controlsShown) =>
          preview &&
          tv.power && (
            <TvPreview
              tv={tv}
              programStart={program?.startAt}
              programEnd={program?.endAt}
              controlsShown={controlsShown}
            />
          )
        }
      </TvControlBar>

      {tv.power && tv.channelId !== undefined && (
        <TvLivePanels
          tv={tv}
          channelId={tv.channelId}
          disabled={disabled}
          send={send}
          receivedAt={receivedAt}
        />
      )}

      <div>
        <div className="mb-2 flex items-baseline justify-between">
          <h3 className="text-base font-bold">{t('tv.remote.channels')}</h3>
          <Link to="/guide" className="text-sm">
            {t('tv.remote.guide')}
          </Link>
        </div>
        <OnAirList
          currentChannelId={tv.power ? tv.channelId : undefined}
          disabled={disabled}
          onSelect={(channelId) => send(channelControl(tv, channelId))}
        />
      </div>
    </div>
  );
};

/**
 * TV で見ている番組のデータ放送のリモコンと実況コメントのリスト（どちらもたためる）。
 * データ放送は TV に出し、押したキーを server から TV に渡す。押せるボタンは TV が知らせた文書の状態で決める
 */
const TvLivePanels = ({
  tv,
  channelId,
  disabled,
  send,
  receivedAt,
}: {
  tv: Tv;
  channelId: number;
  disabled: boolean;
  send: (c: TvControl) => void;
  receivedAt: number;
}) => {
  const broadcasting = useBroadcasting();
  const schedule = broadcasting.data?.find((s) => s.channel.id === channelId);
  const program = schedule?.programs[0];
  const jikkyo = useJikkyo(
    program && schedule
      ? {
          name: program.name,
          startAt: program.startAt,
          endAt: program.endAt,
          channelType: schedule.channel.channelType,
        }
      : undefined,
  );
  const feed = useLiveCommentFeed(jikkyo.available ? jikkyo.channel.id : undefined);
  // コメントリストは TV の再生位置に合わせ、時間を押したら TV をその位置へ動かす（再生バーと同じもの）。
  // TV の再生位置がまだ分からなければ、最新までのコメントを出す
  const playback = useTvPlayback(tv, receivedAt, send);
  const handle = useRef<PlaybackHandle>(undefined);
  handle.current = playback?.handle ?? {
    wallTime: () => Date.now(),
    seek: () => {},
    ranges: () => [{ from: 0, to: Date.now() }],
  };

  const datacast = tv.playback?.channelId === channelId ? tv.playback.datacast : undefined;
  const state = tvRemoteState(datacast);
  const remote = state && {
    ...state,
    press: (key: number) => send({ datacastKey: key }),
  };
  const disabledReason = remoteUnavailableReason(tv) ?? datacast?.disabledReason;

  return (
    <div className="flex flex-col gap-4">
      <DataRemote
        remote={disabled ? undefined : remote}
        disabledReason={disabledReason}
        onOpenChange={(open) => send({ datacast: open })}
        keyboard={false}
      />
      {feed && <CommentList feed={feed} programStart={program?.startAt} handle={handle} live />}
    </div>
  );
};

/** TV の名前。管理者は右の鉛筆から変えられる（クリップのタイトルと同じ） */
const TvName = ({ tv }: { tv: Tv }) => {
  const isAdmin = useIsAdmin();
  const rename = useRenameTv();
  return (
    <EditableTitle
      // TV を切り替えたら、入力中の名前は捨てる
      key={tv.id}
      value={tv.name}
      editLabel={isAdmin ? t('tv.admin.rename') : undefined}
      inputLabel={t('tv.admin.name')}
      submitLabel={t('tv.admin.renameSubmit')}
      maxLength={32}
      pending={rename.isPending}
      error={rename.error}
      onSubmit={(name, done) => rename.mutate({ id: tv.id, name }, { onSuccess: done })}
    >
      <h2 className="min-w-0 truncate text-lg font-bold">{tv.name}</h2>
    </EditableTitle>
  );
};

/** 端末のエージェントの状態の説明（つながっていない、古い、使える） */
const agentStatusLabel = (agent: Tv['agent']) => {
  if (!agent) return t('tv.admin.agentOffline');
  if (agent.outdated) return t('tv.admin.agentOutdated');
  return t('tv.admin.agentReady');
};

/** TV の登録の削除と、端末のエージェントの状態（管理者だけ） */
const TvAdmin = ({ tv }: { tv: Tv }) => {
  const remove = useDeleteTv();
  const [confirming, setConfirming] = useState(false);

  return (
    <div className="flex flex-col gap-2">
      <h2 className="text-base font-bold">{t('tv.admin.title', { name: tv.name })}</h2>
      <p className="text-muted-foreground text-sm">{agentStatusLabel(tv.agent)}</p>
      <div>
        <Button type="button" variant="destructive" onClick={() => setConfirming(true)}>
          {t('common.delete')}
        </Button>
      </div>
      {remove.error && (
        <p role="alert" className="error text-sm">
          {remove.error.message}
        </p>
      )}
      {confirming && (
        <ConfirmDialog
          title={t('tv.admin.deleteTitle', { name: tv.name })}
          confirmLabel={t('common.delete')}
          danger
          onConfirm={() => {
            setConfirming(false);
            remove.mutate(tv.id);
          }}
          onCancel={() => setConfirming(false)}
        >
          {t('tv.admin.deleteDescription')}
        </ConfirmDialog>
      )}
    </div>
  );
};

/** TV の画面に出ている 6 桁のコードで TV を登録するダイアログ（管理者だけ） */
const RegisterTvDialog = ({
  onRegistered,
  onCancel,
}: {
  onRegistered: (tv: Tv) => void;
  onCancel: () => void;
}) => {
  const register = useRegisterTv();
  const [code, setCode] = useState('');
  const [name, setName] = useState('');
  const validCode = /^\d{6}$/.test(code);

  return (
    <ConfirmDialog
      title={t('tv.register.title')}
      confirmLabel={t('tv.register.submit')}
      confirmDisabled={!validCode || name.trim() === '' || register.isPending}
      onConfirm={() => register.mutate({ code, name: name.trim() }, { onSuccess: onRegistered })}
      onCancel={onCancel}
    >
      <p className="program-dialog-meta">
        {t('tv.register.howto', { url: `${window.location.origin}/tv` })}
      </p>
      <div className="flex flex-col gap-2">
        <Input
          className="font-mono tracking-widest"
          inputMode="numeric"
          autoComplete="off"
          placeholder="000000"
          aria-label={t('tv.register.code')}
          data-autofocus
          value={code}
          maxLength={6}
          onChange={(e) => setCode(e.target.value.replace(/\D/g, ''))}
        />
        <Input
          placeholder={t('tv.register.namePlaceholder')}
          aria-label={t('tv.register.name')}
          value={name}
          maxLength={32}
          onChange={(e) => setName(e.target.value)}
        />
        {register.error && (
          <p role="alert" className="error m-0 text-sm">
            {register.error.message}
          </p>
        )}
      </div>
    </ConfirmDialog>
  );
};
