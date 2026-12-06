import { type FormEvent, useEffect, useState } from 'react';
import {
  type StorageAction,
  useStorageStatus,
  useUpdateStorageLimit,
} from '../../api/kagami/storage.ts';
import { SettingsPanel } from '../../components/SettingsPanel.tsx';
import { Button } from '../../components/ui/button.tsx';
import { Input } from '../../components/ui/input.tsx';
import { Label } from '../../components/ui/label.tsx';
import { t } from '../../i18n/index.ts';
import { StorageSummary } from '../recorded/StorageStatus.tsx';

const GB = 1000 ** 3;

const ACTIONS: StorageAction[] = ['block', 'remove', 'warn'];

/** 録画の容量の上限と、超えたときの動作 */
export const StorageSettings = () => {
  const status = useStorageStatus();
  const limit = status.data?.limit;
  const update = useUpdateStorageLimit();
  const [gb, setGb] = useState('');
  const [action, setAction] = useState<StorageAction>('block');
  useEffect(() => {
    if (!limit) return;
    setGb(String(limit.bytes / GB));
    setAction(limit.action);
  }, [limit]);

  const value = Number(gb);
  const invalid = gb.trim() === '' || !Number.isFinite(value) || value < 0;

  const submit = (e: FormEvent) => {
    e.preventDefault();
    if (!invalid) update.mutate({ bytes: Math.round(value * GB), action });
  };

  return (
    <form onSubmit={submit}>
      <SettingsPanel
        title={t('appSettings.storage')}
        description={t('appSettings.storage.description')}
        footer={
          <>
            {update.isSuccess && (
              <span className="mr-auto text-sm text-muted-foreground">
                {t('appSettings.saved')}
              </span>
            )}
            <Button type="submit" disabled={!limit || invalid || update.isPending}>
              {t('appSettings.save')}
            </Button>
          </>
        }
      >
        <StorageSummary />
        {status.error && <p className="error m-0">{status.error.message}</p>}
        <div className="flex flex-wrap gap-5">
          <div className="flex flex-col gap-2">
            <Label htmlFor="storage-limit">{t('appSettings.storage.limit')}</Label>
            <Input
              id="storage-limit"
              type="number"
              min={0}
              step="any"
              value={gb}
              disabled={!limit}
              aria-invalid={invalid || undefined}
              onChange={(e) => setGb(e.target.value)}
              className="w-36"
            />
            <p className="m-0 text-xs text-muted-foreground">
              {t('appSettings.storage.limit.hint')}
            </p>
          </div>
          <div className="flex flex-col gap-2">
            <Label htmlFor="storage-action">{t('appSettings.storage.action')}</Label>
            <select
              id="storage-action"
              value={action}
              disabled={!limit}
              onChange={(e) => setAction(e.target.value as StorageAction)}
            >
              {ACTIONS.map((key) => (
                <option key={key} value={key}>
                  {t(`appSettings.storage.action.${key}`)}
                </option>
              ))}
            </select>
          </div>
        </div>
        {limit && invalid && <p className="error m-0">{t('appSettings.storage.invalid')}</p>}
        {update.error && <p className="error m-0">{update.error.message}</p>}
      </SettingsPanel>
    </form>
  );
};
