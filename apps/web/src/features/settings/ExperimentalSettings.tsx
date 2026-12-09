import { type FormEvent, useEffect, useState } from 'react';
import {
  useExperimentalSettings,
  useUpdateExperimentalSettings,
} from '../../api/kagami/experimental.ts';
import { SettingsPanel } from '../../components/SettingsPanel.tsx';
import { Button } from '../../components/ui/button.tsx';
import { t } from '../../i18n/index.ts';

/** 試験的な機能をアプリ全体で有効にするか */
export const ExperimentalSettings = () => {
  const settings = useExperimentalSettings();
  const update = useUpdateExperimentalSettings();
  const current = settings.data?.enabled;
  const [enabled, setEnabled] = useState<boolean>();
  useEffect(() => {
    if (current !== undefined) setEnabled(current);
  }, [current]);

  const submit = (e: FormEvent) => {
    e.preventDefault();
    if (enabled !== undefined) update.mutate({ enabled });
  };

  return (
    <form onSubmit={submit}>
      <SettingsPanel
        title={t('experimental.admin.app')}
        description={t('appSettings.experimental.description')}
        footer={
          <>
            {update.isSuccess && (
              <span className="mr-auto text-sm text-muted-foreground">
                {t('appSettings.saved')}
              </span>
            )}
            <Button
              type="submit"
              disabled={enabled === undefined || enabled === current || update.isPending}
            >
              {t('appSettings.save')}
            </Button>
          </>
        }
      >
        {settings.error && <p className="error m-0">{settings.error.message}</p>}
        <label className="flex cursor-pointer items-start gap-3 rounded-lg border p-3">
          <input
            type="checkbox"
            className="mt-0.5 size-4 accent-primary"
            checked={enabled ?? false}
            disabled={enabled === undefined}
            onChange={(e) => setEnabled(e.target.checked)}
          />
          <span>
            <span className="block text-sm font-medium">
              {t('appSettings.experimental.enabled')}
            </span>
            <span className="block text-sm text-muted-foreground">
              {t('appSettings.experimental.enabled.description')}
            </span>
          </span>
        </label>
        {update.error && <p className="error m-0">{update.error.message}</p>}
      </SettingsPanel>
    </form>
  );
};
