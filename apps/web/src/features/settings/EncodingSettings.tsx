import { type FormEvent, type ReactNode, useEffect, useId, useState } from 'react';
import { type Encoding, useEncoding, useUpdateEncoding } from '../../api/kagami/encoding.ts';
import { SettingsPanel } from '../../components/SettingsPanel.tsx';
import { Button } from '../../components/ui/button.tsx';
import { Input } from '../../components/ui/input.tsx';
import { Label } from '../../components/ui/label.tsx';
import { t } from '../../i18n/index.ts';
import {
  AUDIO_BITRATE,
  CRF,
  DEINTERLACES,
  encodingProblems,
  PRESETS,
  PROFILES,
  sameEncoding,
  VIDEO_BITRATE,
} from '../../lib/encodingSettings.ts';

/**
 * H.264 の変換設定。transcoder は起動したときに読むので、保存しても transcoder を再起動するまでは前の設定で変換する。
 * 保存した設定と transcoder がいま使っている設定が違えば、まだ反映されていないと出す
 */
export const EncodingSettings = () => {
  const status = useEncoding();
  const update = useUpdateEncoding();
  const saved = status.data?.saved;
  const active = status.data?.active;
  const [draft, setDraft] = useState<Encoding>();
  useEffect(() => {
    if (saved) setDraft(saved);
  }, [saved]);

  const problems = draft ? encodingProblems(draft) : [];
  const changed = draft !== undefined && saved !== undefined && !sameEncoding(draft, saved);
  const pending = saved !== undefined && active != null && !sameEncoding(saved, active.settings);
  const gpu = active?.hwaccel === 'vaapi';

  const submit = (e: FormEvent) => {
    e.preventDefault();
    if (draft && problems.length === 0) update.mutate(draft);
  };
  const edit = (change: (d: Encoding) => Encoding) => setDraft((d) => d && change(d));
  const setArchive = (patch: Partial<Encoding['archive']>) =>
    edit((d) => ({ ...d, archive: { ...d.archive, ...patch } }));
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
        title={t('appSettings.encoding')}
        description={t('appSettings.encoding.description')}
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
        {active?.error && <p className="error m-0">{active.error}</p>}
        {status.data?.activeError && <p className="error m-0">{status.data.activeError}</p>}
        {status.error && <p className="error m-0">{status.error.message}</p>}
        {draft && (
          <>
            <Section title={t('appSettings.encoding.common')}>
              <Choice
                label={t('appSettings.encoding.profile')}
                value={draft.profile}
                options={PROFILES}
                onChange={(profile) => edit((d) => ({ ...d, profile }))}
              />
              <Choice
                label={t('appSettings.encoding.deinterlace')}
                value={draft.deinterlace}
                options={DEINTERLACES}
                optionLabel={(v) => (v === 'none' ? t('appSettings.encoding.deinterlace.none') : v)}
                hint={gpu ? t('appSettings.encoding.deinterlace.gpu') : undefined}
                onChange={(deinterlace) => edit((d) => ({ ...d, deinterlace }))}
              />
            </Section>
            <Section
              title={t('appSettings.encoding.live')}
              description={t('appSettings.encoding.live.description')}
            >
              <Choice
                label={t('appSettings.encoding.preset')}
                value={draft.live.preset}
                options={PRESETS}
                hint={gpu ? t('appSettings.encoding.preset.gpu') : undefined}
                onChange={(preset) => edit((d) => ({ ...d, live: { ...d.live, preset } }))}
              />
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
            </Section>
            <Section
              title={t('appSettings.encoding.archive')}
              description={t('appSettings.encoding.archive.description')}
            >
              <Choice
                label={t('appSettings.encoding.preset')}
                value={draft.archive.preset}
                options={PRESETS}
                onChange={(preset) => setArchive({ preset })}
              />
              <div className="flex flex-wrap gap-5">
                <NumberField
                  label={t('appSettings.encoding.crf')}
                  hint={t('appSettings.encoding.crf.hint')}
                  value={draft.archive.crf}
                  range={CRF}
                  onChange={(crf) => setArchive({ crf })}
                />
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
            </Section>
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

const Section = ({
  title,
  description,
  children,
}: {
  title: string;
  description?: string;
  children: ReactNode;
}) => (
  <fieldset className="m-0 flex flex-col gap-4 border-0 p-0">
    <div>
      <legend className="text-sm font-semibold">{title}</legend>
      {description && <p className="m-0 mt-1 text-xs text-muted-foreground">{description}</p>}
    </div>
    {children}
  </fieldset>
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
    <div className="flex flex-col gap-2">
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
