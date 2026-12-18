import { type FormEvent, useEffect, useState } from 'react';
import {
  LIVE_THUMBNAIL_MODES,
  type LiveThumbnailMode,
  useLiveThumbnailSettings,
  useUpdateLiveThumbnailSettings,
} from '../../api/kagami/liveThumbnails.ts';
import { SettingsPanel } from '../../components/SettingsPanel.tsx';
import { Button } from '../../components/ui/button.tsx';
import { Label } from '../../components/ui/label.tsx';
import { t } from '../../i18n/index.ts';

/**
 * 放送中の番組の一覧に出すサムネイルを集めるか。
 * 空いているチューナーで局を順に受信して 1 枚ずつ取る（視聴・録画・番組表の取得が使うときは譲る）
 */
export const LiveThumbnailSettings = () => {
  const settings = useLiveThumbnailSettings();
  const update = useUpdateLiveThumbnailSettings();
  const current = settings.data?.mode;
  const [mode, setMode] = useState<LiveThumbnailMode>();
  useEffect(() => {
    if (current !== undefined) setMode(current);
  }, [current]);

  const submit = (e: FormEvent) => {
    e.preventDefault();
    if (mode !== undefined) update.mutate({ mode });
  };

  return (
    <form onSubmit={submit}>
      <SettingsPanel
        footer={
          <>
            {update.isSuccess && (
              <span className="mr-auto text-sm text-muted-foreground">
                {t('appSettings.saved')}
              </span>
            )}
            <Button
              type="submit"
              disabled={mode === undefined || mode === current || update.isPending}
            >
              {t('appSettings.save')}
            </Button>
          </>
        }
      >
        {settings.error && <p className="error m-0">{settings.error.message}</p>}
        <div className="flex flex-col gap-2">
          <Label htmlFor="live-thumbnails-mode">{t('appSettings.onAir.thumbnails')}</Label>
          <select
            id="live-thumbnails-mode"
            className="w-72 max-w-full"
            value={mode ?? ''}
            disabled={mode === undefined}
            onChange={(e) => setMode(e.target.value as LiveThumbnailMode)}
          >
            {LIVE_THUMBNAIL_MODES.map((value) => (
              <option key={value} value={value}>
                {t(`appSettings.onAir.thumbnails.${value}`)}
              </option>
            ))}
          </select>
        </div>
        {update.error && <p className="error m-0">{update.error.message}</p>}
      </SettingsPanel>
    </form>
  );
};
