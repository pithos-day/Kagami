import { type FormEvent, useEffect, useState } from 'react';
import {
  type CmSettings as Settings,
  useCmSettings,
  useUpdateCmSettings,
} from '../../api/kagami/cmSettings.ts';
import { SettingsPanel } from '../../components/SettingsPanel.tsx';
import { Button } from '../../components/ui/button.tsx';
import { Input } from '../../components/ui/input.tsx';
import { Label } from '../../components/ui/label.tsx';
import { t } from '../../i18n/index.ts';
import {
  buildCmSettings,
  CM_SETTINGS_RANGE,
  type CmSettingsNumberField,
} from '../../lib/cmSettings.ts';

type Texts = Record<CmSettingsNumberField, string>;

const toTexts = (s: Settings): Texts => ({
  minPrograms: String(s.minPrograms),
  harvestParallel: String(s.harvestParallel),
  harvestThreads: String(s.harvestThreads),
});

const same = (a: Settings, b: Settings) =>
  a.useUnjudged === b.useUnjudged &&
  a.minPrograms === b.minPrograms &&
  a.harvestParallel === b.harvestParallel &&
  a.harvestThreads === b.harvestThreads;

/** 数を入れる 1 項目。範囲の外なら理由を出す */
const NumberField = ({
  field,
  value,
  disabled,
  invalid,
  onChange,
}: {
  field: CmSettingsNumberField;
  value: string;
  disabled: boolean;
  invalid: boolean;
  onChange: (value: string) => void;
}) => {
  const { min, max } = CM_SETTINGS_RANGE[field];
  const id = `cm-${field}`;
  return (
    <div className="flex flex-col gap-2">
      <Label htmlFor={id}>{t(`appSettings.cm.${field}`)}</Label>
      <Input
        id={id}
        type="number"
        min={min}
        max={max}
        step={1}
        value={value}
        disabled={disabled}
        aria-invalid={invalid || undefined}
        onChange={(e) => onChange(e.target.value)}
        className="w-28"
      />
      <p className="m-0 text-xs text-muted-foreground">{t(`appSettings.cm.${field}.hint`)}</p>
      {invalid && <p className="error m-0 text-sm">{t('appSettings.cm.invalid', { min, max })}</p>}
    </div>
  );
};

/**
 * CM の検出の設定。指紋で CM を見つけるときに使う CM の条件と、録画から CM を集めるときの負荷の上限
 */
export const CmSettings = () => {
  const settings = useCmSettings();
  const update = useUpdateCmSettings();
  const current = settings.data;
  const [useUnjudged, setUseUnjudged] = useState<boolean>();
  const [texts, setTexts] = useState<Texts>();
  useEffect(() => {
    if (current) {
      setUseUnjudged(current.useUnjudged);
      setTexts(toTexts(current));
    }
  }, [current]);

  const built =
    useUnjudged === undefined || texts === undefined
      ? undefined
      : buildCmSettings(useUnjudged, texts);
  const invalid = built && 'invalid' in built ? built.invalid : [];
  const next = built && 'settings' in built ? built.settings : undefined;
  const changed = next !== undefined && current !== undefined && !same(next, current);
  const loaded = texts !== undefined;

  const submit = (e: FormEvent) => {
    e.preventDefault();
    if (next) update.mutate(next);
  };
  const field = (name: CmSettingsNumberField, disabled = false) => (
    <NumberField
      field={name}
      value={texts?.[name] ?? ''}
      disabled={!loaded || disabled}
      invalid={invalid.includes(name)}
      onChange={(value) => setTexts((prev) => (prev ? { ...prev, [name]: value } : prev))}
    />
  );

  return (
    <form onSubmit={submit}>
      <SettingsPanel
        footer={
          <>
            {update.isSuccess && !changed && (
              <span className="mr-auto text-sm text-muted-foreground">
                {t('appSettings.saved')}
              </span>
            )}
            <Button type="submit" disabled={!changed || update.isPending}>
              {t('appSettings.save')}
            </Button>
          </>
        }
      >
        {settings.error && <p className="error m-0">{settings.error.message}</p>}
        <section className="flex flex-col gap-3">
          <h2 className="m-0 text-base font-semibold">{t('appSettings.cm.harvest')}</h2>
          <p className="m-0 text-sm text-muted-foreground">
            {t('appSettings.cm.harvest.description')}
          </p>
          <div className="flex flex-wrap gap-5">
            {field('harvestParallel')}
            {field('harvestThreads')}
          </div>
        </section>
        <section className="flex flex-col gap-3">
          <h2 className="m-0 text-base font-semibold">{t('appSettings.cm.match')}</h2>
          <p className="m-0 text-sm text-muted-foreground">
            {t('appSettings.cm.match.description')}
          </p>
          <label className="flex cursor-pointer items-start gap-3 rounded-lg border p-3">
            <input
              type="checkbox"
              className="mt-0.5 size-4 accent-primary"
              checked={useUnjudged ?? false}
              disabled={!loaded}
              onChange={(e) => setUseUnjudged(e.target.checked)}
            />
            <span>
              <span className="block text-sm font-medium">{t('appSettings.cm.useUnjudged')}</span>
              <span className="block text-sm text-muted-foreground">
                {t('appSettings.cm.useUnjudged.description')}
              </span>
            </span>
          </label>
          {field('minPrograms', useUnjudged === false)}
        </section>
        {update.error && <p className="error m-0">{update.error.message}</p>}
      </SettingsPanel>
    </form>
  );
};
