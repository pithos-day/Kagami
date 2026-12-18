import { ChevronLeft } from 'lucide-react';
import { useEffect, useRef, useState } from 'react';
import { Link, useParams } from 'react-router';
import { putTvPreference, useTvs } from '../../api/kagami/tvs.ts';
import { CheckboxField } from '../../components/CheckboxField.tsx';
import { SettingsPage, SettingsPanel } from '../../components/SettingsPanel.tsx';
import { Button } from '../../components/ui/button.tsx';
import { Label } from '../../components/ui/label.tsx';
import { Slider } from '../../components/ui/slider.tsx';
import { t } from '../../i18n/index.ts';
import { settingDefaults, tvPreferenceKeys } from '../../lib/settingDefaults.ts';
import { type SettingTarget, SettingTargetProvider, useSetting } from '../../lib/settingTarget.tsx';
import { clockSetting } from '../player/playerPrefs.ts';
import { CommentSettings } from '../settings/AppearancePage.tsx';
import {
  CmAutoSkipSettings,
  CmDetectionSettings,
  CmEffectSettings,
} from '../settings/CmEffectSettings.tsx';
import { syncDelaySetting, tvPreferenceStores } from './tvPreferences.ts';

/** 変えてから server に送るまで（ms）。スライダーを動かす間に何度も送らない */
const PUSH_DELAY = 400;

/**
 * TV ごとの外観設定。自分の外観設定と同じ部品で、TV に保存した設定を読み書きする。
 * リモコンを使える人ならだれでも変えられる（音量と同じ）
 */
export const TvAppearancePage = () => {
  const { tvId } = useParams();
  const tvs = useTvs();
  const tv = tvs.data?.find((x) => x.id === tvId);
  // 送るのを待っている値。届くまでは画面にこちらを出す
  const [pending, setPending] = useState<Record<string, string>>({});
  const timers = useRef(new Map<string, ReturnType<typeof setTimeout>>());
  const [error, setError] = useState<string>();
  const [copying, setCopying] = useState(false);
  useEffect(() => {
    const current = timers.current;
    return () => {
      for (const timer of current.values()) clearTimeout(timer);
    };
  }, []);

  if (tvs.error) return <p className="error p-4">{tvs.error.message}</p>;
  if (!tvs.data) return <p className="muted p-4">{t('common.loading')}</p>;
  if (!tv) return <p className="error p-4">{t('tv.appearance.notFound')}</p>;

  const saved = tv.preferences ?? {};
  const send = async (key: string, value: string) => {
    try {
      await putTvPreference(tv.id, key, value);
      setError(undefined);
    } catch (e) {
      setError(e instanceof Error ? e.message : String(e));
    } finally {
      // 送った値のまま変わっていなければ、待っている値から外す（server の値が SSE で届く）
      setPending((p) => {
        if (p[key] !== value) return p;
        const { [key]: _, ...rest } = p;
        return rest;
      });
    }
  };
  const target: SettingTarget = {
    useValue: (store) => store.parse(pending[store.key] ?? saved[store.key] ?? null),
    set: (store, value) => {
      const stored = store.serialize(value);
      setPending((p) => ({ ...p, [store.key]: stored }));
      clearTimeout(timers.current.get(store.key));
      timers.current.set(
        store.key,
        setTimeout(() => void send(store.key, stored), PUSH_DELAY),
      );
    },
  };
  // 自分の外観設定（このブラウザで使っている値）を、この TV に写す
  const copyMine = async () => {
    setCopying(true);
    try {
      await Promise.all(
        tvPreferenceKeys.map((key) =>
          putTvPreference(tv.id, key, tvPreferenceStores[key].current()),
        ),
      );
      setError(undefined);
    } catch (e) {
      setError(e instanceof Error ? e.message : String(e));
    } finally {
      setCopying(false);
    }
  };

  return (
    <div className="mx-auto flex max-w-3xl flex-col gap-4 p-4">
      <Link to={`/remote/${tv.id}`} className="flex items-center gap-1 text-sm">
        <ChevronLeft className="size-4" aria-hidden />
        {t('tv.remote.title')}
      </Link>
      <SettingsPage
        title={t('tv.appearance.title', { name: tv.name })}
        description={t('tv.appearance.description')}
      >
        <div className="flex flex-wrap items-center gap-3">
          <Button variant="outline" disabled={copying} onClick={() => void copyMine()}>
            {t('tv.appearance.copy')}
          </Button>
          <span className="text-sm text-muted-foreground">
            {t('tv.appearance.copy.description')}
          </span>
        </div>
        {error && (
          <p role="alert" className="error text-sm">
            {error}
          </p>
        )}
        <SettingTargetProvider target={target}>
          <CommentSettings forTv />
          <TvClockSettings />
          <CmDetectionSettings />
          <CmAutoSkipSettings />
          <CmEffectSettings />
          <TvSyncDelaySettings />
        </SettingTargetProvider>
      </SettingsPage>
    </div>
  );
};

/** 録画を流すとき、放送当時の時刻を右上に出すか */
const TvClockSettings = () => {
  const [clock, setClock] = useSetting(clockSetting);
  return (
    <SettingsPanel title={t('tv.appearance.clock')}>
      <CheckboxField
        label={t('player.clock')}
        description={t('tv.appearance.clock.description')}
        checked={clock}
        onChange={setClock}
      />
    </SettingsPanel>
  );
};

/** TV の映像が画面に出るまでの遅れ。手元に出す TV の映像を、TV の画面とそろえるのに使う */
const TvSyncDelaySettings = () => {
  const [delay, setDelay] = useSetting(syncDelaySetting);
  const fallback = settingDefaults['kagami.tv.syncDelay'];
  return (
    <SettingsPanel
      title={t('tv.appearance.syncDelay')}
      description={t('tv.appearance.syncDelay.description')}
      footer={
        <Button variant="outline" disabled={delay === fallback} onClick={() => setDelay(fallback)}>
          {t('appearance.reset')}
        </Button>
      }
    >
      <div className="flex flex-col gap-2">
        <div className="flex items-center justify-between">
          <Label htmlFor="tv-sync-delay">{t('tv.appearance.syncDelay.label')}</Label>
          <span className="text-sm text-muted-foreground tabular-nums">{delay} ms</span>
        </div>
        <Slider
          id="tv-sync-delay"
          aria-label={t('tv.appearance.syncDelay.label')}
          value={[delay]}
          min={-1000}
          max={3000}
          step={10}
          onValueChange={([next]) => next !== undefined && setDelay(next)}
        />
      </div>
    </SettingsPanel>
  );
};
