import { type FormEvent, useEffect, useId, useState } from 'react';
import {
  type Encoder,
  type Encoding,
  type PreviewMode,
  useEncoding,
  useUpdateEncoding,
} from '../../api/kagami/encoding.ts';
import { SettingsPanel } from '../../components/SettingsPanel.tsx';
import { Button } from '../../components/ui/button.tsx';
import { Input } from '../../components/ui/input.tsx';
import { Label } from '../../components/ui/label.tsx';
import { t } from '../../i18n/index.ts';
import {
  AUDIO_BITRATE,
  DEINTERLACES,
  encodingProblems,
  PRESETS,
  PROFILES,
  QUALITY,
  sameEncoding,
  VIDEO_BITRATE,
} from '../../lib/encodingSettings.ts';

type Tab = 'live' | 'archive' | 'preview';
const TABS: Tab[] = ['live', 'archive', 'preview'];
const PREVIEW_MODES: readonly PreviewMode[] = ['prebuilt', 'ondemand'];

const tabClass =
  'rounded-md px-3 py-1 text-sm font-medium text-muted-foreground transition-colors hover:text-foreground';
const activeTabClass = 'bg-background text-foreground shadow-sm';

/**
 * H.264 の変換設定。再生（HLS）と録画の保存用の mp4 をタブで切り替えて決める。
 * transcoder は起動したときに読むので、保存しても transcoder を再起動するまでは前の設定で変換する。
 * 保存した設定と transcoder がいま使っている設定が違えば、まだ反映されていないと出す
 */
export const EncodingSettings = () => {
  const status = useEncoding();
  const update = useUpdateEncoding();
  const saved = status.data?.saved;
  const active = status.data?.active;
  const [draft, setDraft] = useState<Encoding>();
  const [tab, setTab] = useState<Tab>('live');
  const tabsId = useId();
  useEffect(() => {
    if (saved) setDraft(saved);
  }, [saved]);

  const problems = draft ? encodingProblems(draft) : [];
  const changed = draft !== undefined && saved !== undefined && !sameEncoding(draft, saved);
  const pending = saved !== undefined && active != null && !sameEncoding(saved, active.settings);
  // transcoder に届かないときは分からないので、GPU も選べるようにしておく
  const gpuAvailable = active?.hwaccel !== 'software';

  const submit = (e: FormEvent) => {
    e.preventDefault();
    if (draft && problems.length === 0) update.mutate(draft);
  };
  const edit = (change: (d: Encoding) => Encoding) => setDraft((d) => d && change(d));
  const setLive = (patch: Partial<Encoding['live']>) =>
    edit((d) => ({ ...d, live: { ...d.live, ...patch } }));
  const setArchive = (patch: Partial<Encoding['archive']>) =>
    edit((d) => ({ ...d, archive: { ...d.archive, ...patch } }));
  const setPreview = (patch: Partial<Encoding['preview']>) =>
    edit((d) => ({ ...d, preview: { ...d.preview, ...patch } }));
  const setQuality = (name: string, patch: Partial<Encoding['live']['qualities'][number]>) =>
    edit((d) => ({
      ...d,
      live: {
        ...d.live,
        qualities: d.live.qualities.map((q) => (q.name === name ? { ...q, ...patch } : q)),
      },
    }));

  return (
    <form onSubmit={submit}>
      <SettingsPanel
        footer={
          <>
            {update.isSuccess && !changed && (
              <span className="mr-auto text-sm text-muted-foreground">
                {t('appSettings.encoding.savedRestart')}
              </span>
            )}
            <Button
              type="button"
              variant="outline"
              disabled={!draft || !status.data || sameEncoding(draft, status.data.defaults)}
              onClick={() => status.data && setDraft(status.data.defaults)}
            >
              {t('appSettings.encoding.reset')}
            </Button>
            <Button
              type="submit"
              disabled={!draft || !changed || problems.length > 0 || update.isPending}
            >
              {t('appSettings.save')}
            </Button>
          </>
        }
      >
        <p className="m-0 rounded-md border bg-muted/40 px-3 py-2 text-sm">
          {t('appSettings.encoding.restart')}
        </p>
        {pending && (
          <p className="m-0 rounded-md border border-amber-500/50 bg-amber-500/10 px-3 py-2 text-sm">
            {t('appSettings.encoding.pending')}
            <code className="ml-1 rounded bg-muted px-1">docker compose restart transcoder</code>
          </p>
        )}
        {active?.notes?.map((note) => (
          <p
            key={note}
            className="m-0 rounded-md border border-amber-500/50 bg-amber-500/10 px-3 py-2 text-sm"
          >
            {note}
          </p>
        ))}
        {active?.error && <p className="error m-0">{active.error}</p>}
        {status.data?.activeError && <p className="error m-0">{status.data.activeError}</p>}
        {status.error && <p className="error m-0">{status.error.message}</p>}
        {draft && (
          <>
            <div
              role="tablist"
              aria-label={t('appSettings.encoding.tabs')}
              className="inline-flex gap-1 self-start rounded-lg bg-muted p-1"
            >
              {TABS.map((key) => (
                <button
                  key={key}
                  type="button"
                  role="tab"
                  id={`${tabsId}-${key}`}
                  aria-selected={tab === key}
                  aria-controls={`${tabsId}-${key}-panel`}
                  className={`${tabClass} ${tab === key ? activeTabClass : ''}`}
                  onClick={() => setTab(key)}
                >
                  {t(`appSettings.encoding.${key}`)}
                </button>
              ))}
            </div>
            <div
              role="tabpanel"
              id={`${tabsId}-${tab}-panel`}
              aria-labelledby={`${tabsId}-${tab}`}
              className="flex flex-col gap-4"
            >
              <p className="m-0 text-xs text-muted-foreground">
                {t(`appSettings.encoding.${tab}.description`)}
              </p>
              {tab === 'preview' ? (
                <div className="flex flex-col gap-5">
                  <div className="flex flex-col gap-2">
                    <Choice
                      label={t('appSettings.encoding.preview.recorded')}
                      value={draft.preview.recorded}
                      options={PREVIEW_MODES}
                      optionLabel={(v) => t(`appSettings.encoding.preview.${v as PreviewMode}`)}
                      onChange={(v) => setPreview({ recorded: v as PreviewMode })}
                    />
                    <p className="m-0 max-w-xl text-xs text-muted-foreground">
                      {t('appSettings.encoding.preview.recorded.hint')}
                    </p>
                  </div>
                  <div className="flex flex-col gap-2">
                    <Choice
                      label={t('appSettings.encoding.preview.live')}
                      value={draft.preview.live}
                      options={PREVIEW_MODES}
                      optionLabel={(v) => t(`appSettings.encoding.preview.${v as PreviewMode}`)}
                      onChange={(v) => setPreview({ live: v as PreviewMode })}
                    />
                    <p className="m-0 max-w-xl text-xs text-muted-foreground">
                      {t('appSettings.encoding.preview.live.hint')}
                    </p>
                  </div>
                </div>
              ) : tab === 'live' ? (
                <>
                  <EncoderChoice
                    value={draft.live.encoder}
                    gpuAvailable={gpuAvailable}
                    onChange={(encoder) => setLive({ encoder })}
                  />
                  <div className="flex flex-wrap gap-5">
                    <Choice
                      label={t('appSettings.encoding.profile')}
                      value={draft.live.profile}
                      options={PROFILES}
                      onChange={(profile) => setLive({ profile })}
                    />
                    <DeinterlaceChoice
                      value={draft.live.deinterlace}
                      gpu={draft.live.encoder === 'vaapi'}
                      onChange={(deinterlace) => setLive({ deinterlace })}
                    />
                    {draft.live.encoder === 'software' && (
                      <Choice
                        label={t('appSettings.encoding.preset')}
                        value={draft.live.preset}
                        options={PRESETS}
                        onChange={(preset) => setLive({ preset })}
                      />
                    )}
                  </div>
                  <p className="m-0 text-xs text-muted-foreground">
                    {t('appSettings.encoding.live.bitrate')}
                  </p>
                  {draft.live.qualities.map((q) => (
                    <div key={q.name} className="flex flex-wrap gap-5">
                      <NumberField
                        label={t('appSettings.encoding.videoBitrate', { name: q.name })}
                        value={q.videoBitrateKbps}
                        range={VIDEO_BITRATE}
                        onChange={(v) => setQuality(q.name, { videoBitrateKbps: v })}
                      />
                      <NumberField
                        label={t('appSettings.encoding.audioBitrate', { name: q.name })}
                        value={q.audioBitrateKbps}
                        range={AUDIO_BITRATE}
                        onChange={(v) => setQuality(q.name, { audioBitrateKbps: v })}
                      />
                    </div>
                  ))}
                </>
              ) : (
                <>
                  <EncoderChoice
                    value={draft.archive.encoder}
                    gpuAvailable={gpuAvailable}
                    onChange={(encoder) => setArchive({ encoder })}
                  />
                  <div className="flex flex-wrap gap-5">
                    <Choice
                      label={t('appSettings.encoding.profile')}
                      value={draft.archive.profile}
                      options={PROFILES}
                      onChange={(profile) => setArchive({ profile })}
                    />
                    <DeinterlaceChoice
                      value={draft.archive.deinterlace}
                      onChange={(deinterlace) => setArchive({ deinterlace })}
                    />
                    {draft.archive.encoder === 'software' && (
                      <Choice
                        label={t('appSettings.encoding.preset')}
                        value={draft.archive.preset}
                        options={PRESETS}
                        onChange={(preset) => setArchive({ preset })}
                      />
                    )}
                  </div>
                  <div className="flex flex-wrap gap-5">
                    {draft.archive.encoder === 'software' ? (
                      <NumberField
                        label={t('appSettings.encoding.crf')}
                        hint={t('appSettings.encoding.quality.hint')}
                        value={draft.archive.crf}
                        range={QUALITY}
                        onChange={(crf) => setArchive({ crf })}
                      />
                    ) : (
                      <NumberField
                        label={t('appSettings.encoding.qp')}
                        hint={t('appSettings.encoding.quality.hint')}
                        value={draft.archive.qp}
                        range={QUALITY}
                        onChange={(qp) => setArchive({ qp })}
                      />
                    )}
                    <NumberField
                      label={t('appSettings.encoding.archiveAudio')}
                      value={draft.archive.audioBitrateKbps}
                      range={AUDIO_BITRATE}
                      onChange={(v) => setArchive({ audioBitrateKbps: v })}
                    />
                    <NumberField
                      label={t('appSettings.encoding.subAudio')}
                      value={draft.archive.subAudioBitrateKbps}
                      range={AUDIO_BITRATE}
                      onChange={(v) => setArchive({ subAudioBitrateKbps: v })}
                    />
                  </div>
                </>
              )}
            </div>
            <p className="m-0 text-xs text-muted-foreground">{t('appSettings.encoding.fixed')}</p>
          </>
        )}
        {problems.length > 0 && (
          <ul className="error m-0 pl-5">
            {problems.map((p) => (
              <li key={p}>{p}</li>
            ))}
          </ul>
        )}
        {update.error && <p className="error m-0">{update.error.message}</p>}
      </SettingsPanel>
    </form>
  );
};

/** GPU か CPU か。GPU を使えない環境では GPU を選べない（選んであれば transcoder が CPU で変換する） */
const EncoderChoice = ({
  value,
  gpuAvailable,
  onChange,
}: {
  value: Encoder;
  gpuAvailable: boolean;
  onChange: (value: Encoder) => void;
}) => {
  const id = useId();
  return (
    <div className="flex flex-col gap-2">
      <Label htmlFor={id}>{t('appSettings.encoding.encoder')}</Label>
      <select
        id={id}
        className="w-56"
        value={value}
        onChange={(e) => onChange(e.target.value as Encoder)}
      >
        <option value="vaapi" disabled={!gpuAvailable}>
          {t('appSettings.encoding.encoder.vaapi')}
        </option>
        <option value="software">{t('appSettings.encoding.encoder.software')}</option>
      </select>
      {!gpuAvailable && (
        <p className="m-0 text-xs text-muted-foreground">
          {t('appSettings.encoding.encoder.noGpu')}
        </p>
      )}
    </div>
  );
};

const DeinterlaceChoice = ({
  value,
  gpu = false,
  onChange,
}: {
  value: string;
  /** 再生を GPU で変換するときは deinterlace_vaapi になる */
  gpu?: boolean;
  onChange: (value: string) => void;
}) => (
  <Choice
    label={t('appSettings.encoding.deinterlace')}
    value={value}
    options={DEINTERLACES}
    optionLabel={(v) => (v === 'none' ? t('appSettings.encoding.deinterlace.none') : v)}
    hint={gpu ? t('appSettings.encoding.deinterlace.gpu') : undefined}
    onChange={onChange}
  />
);

const Choice = ({
  label,
  value,
  options,
  optionLabel = (v) => v,
  hint,
  onChange,
}: {
  label: string;
  value: string;
  options: readonly string[];
  optionLabel?: (value: string) => string;
  hint?: string;
  onChange: (value: string) => void;
}) => {
  const id = useId();
  return (
    <div className="flex max-w-56 flex-col gap-2">
      <Label htmlFor={id}>{label}</Label>
      <select id={id} className="w-40" value={value} onChange={(e) => onChange(e.target.value)}>
        {options.map((o) => (
          <option key={o} value={o}>
            {optionLabel(o)}
          </option>
        ))}
      </select>
      {hint && <p className="m-0 text-xs text-muted-foreground">{hint}</p>}
    </div>
  );
};

const NumberField = ({
  label,
  value,
  range,
  hint,
  onChange,
}: {
  label: string;
  value: number;
  range: { min: number; max: number };
  hint?: string;
  onChange: (value: number) => void;
}) => {
  const id = useId();
  const invalid = !Number.isInteger(value) || value < range.min || value > range.max;
  return (
    <div className="flex flex-col gap-2">
      <Label htmlFor={id}>{label}</Label>
      <Input
        id={id}
        type="number"
        min={range.min}
        max={range.max}
        step={1}
        value={Number.isNaN(value) ? '' : value}
        aria-invalid={invalid || undefined}
        // 空にしたら NaN にして、保存できないようにする
        onChange={(e) => onChange(e.target.value === '' ? Number.NaN : Number(e.target.value))}
        className="w-36"
      />
      {hint && <p className="m-0 text-xs text-muted-foreground">{hint}</p>}
    </div>
  );
};
