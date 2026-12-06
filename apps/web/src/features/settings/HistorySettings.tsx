import { type FormEvent, useEffect, useState } from 'react';
import { useHistorySettings, useUpdateHistorySettings } from '../../api/kagami/history.ts';
import { SettingsPanel } from '../../components/SettingsPanel.tsx';
import { Button } from '../../components/ui/button.tsx';
import { Label } from '../../components/ui/label.tsx';
import { t } from '../../i18n/index.ts';

/** 選べる保持期間（日）。0 は無制限 */
const RETENTION_DAYS = [7, 30, 90, 180, 365, 0] as const;

/** 視聴履歴を残す期間。過ぎた履歴はサムネイルごと消える */
export const HistorySettings = () => {
  const settings = useHistorySettings();
  const update = useUpdateHistorySettings();
  const current = settings.data?.retentionDays;
  const [days, setDays] = useState<number>();
  useEffect(() => {
    if (current !== undefined) setDays(current);
  }, [current]);
  // 前に選べた値（API で決めた値）も選べるように残す
  const options = [...new Set([...RETENTION_DAYS, ...(current === undefined ? [] : [current])])];

  const submit = (e: FormEvent) => {
    e.preventDefault();
    if (days !== undefined) update.mutate({ retentionDays: days });
  };

  return (
    <form onSubmit={submit}>
      <SettingsPanel
        title={t('appSettings.history')}
        description={t('appSettings.history.description')}
        footer={
          <>
            {update.isSuccess && (
              <span className="mr-auto text-sm text-muted-foreground">
                {t('appSettings.saved')}
              </span>
            )}
            <Button
              type="submit"
              disabled={days === undefined || days === current || update.isPending}
            >
              {t('appSettings.save')}
            </Button>
          </>
        }
      >
        {settings.error && <p className="error m-0">{settings.error.message}</p>}
        <div className="flex flex-col gap-2">
          <Label htmlFor="history-retention">{t('appSettings.history.retention')}</Label>
          <select
            id="history-retention"
            className="w-40"
            value={days ?? ''}
            disabled={days === undefined}
            onChange={(e) => setDays(Number(e.target.value))}
          >
            {options.map((value) => (
              <option key={value} value={value}>
                {value === 0
                  ? t('appSettings.history.retention.unlimited')
                  : t('appSettings.history.retention.days', { days: value })}
              </option>
            ))}
          </select>
        </div>
        {update.error && <p className="error m-0">{update.error.message}</p>}
      </SettingsPanel>
    </form>
  );
};
