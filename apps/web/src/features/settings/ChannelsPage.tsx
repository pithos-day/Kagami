import { useChannels } from '../../api/epgstation/queries.ts';
import { CheckboxField } from '../../components/CheckboxField.tsx';
import { SettingsPage, SettingsPanel } from '../../components/SettingsPanel.tsx';
import { Button } from '../../components/ui/button.tsx';
import { t } from '../../i18n/index.ts';
import { wavesOf } from '../../lib/channels.ts';
import { ChannelLogo } from '../channels/ChannelLogo.tsx';
import { setChannelsHidden, useChannelFilter } from '../channels/useChannelFilter.ts';
import { WAVE_LABEL } from '../channels/waveLabel.ts';

/** チャンネルの設定。番組表や放送中の一覧に出すチャンネルを、放送波ごとに選ぶ */
export const ChannelsPage = () => {
  const channels = useChannels();
  const { showSub, setShowSub, isMain, isHidden } = useChannelFilter();
  // サブチャンネルは、出す設定のときだけ選べるようにする（選んでも出ないため）
  const choices = channels.data?.filter((c) => showSub || isMain(c.id)) ?? [];
  const hasSub = channels.data?.some((c) => !isMain(c.id)) ?? false;
  return (
    <SettingsPage title={t('channels.title')}>
      <p className="m-0 text-sm text-muted-foreground">{t('channels.description')}</p>
      {channels.error && <p className="error">{channels.error.message}</p>}
      {channels.isPending && <p className="muted">{t('common.loading')}</p>}
      {hasSub && (
        <CheckboxField
          label={t('channels.sub')}
          description={t('channels.sub.description')}
          checked={showSub}
          onChange={setShowSub}
        />
      )}
      {wavesOf(choices).map((wave) => {
        const list = choices.filter((c) => c.channelType === wave);
        const ids = list.map((c) => c.id);
        return (
          <SettingsPanel
            key={wave}
            title={t(WAVE_LABEL[wave])}
            footer={
              <>
                <Button
                  variant="outline"
                  disabled={ids.every(isHidden)}
                  onClick={() => setChannelsHidden(ids, true)}
                >
                  {t('channels.hideAll')}
                </Button>
                <Button
                  variant="outline"
                  disabled={!ids.some(isHidden)}
                  onClick={() => setChannelsHidden(ids, false)}
                >
                  {t('channels.showAll')}
                </Button>
              </>
            }
          >
            <ul className="m-0 grid list-none gap-1 p-0 sm:grid-cols-2">
              {list.map((c) => (
                <li key={c.id} className="min-w-0">
                  <label className="flex cursor-pointer items-center gap-3 rounded-md px-2 py-1.5 text-sm hover:bg-accent">
                    <input
                      type="checkbox"
                      className="size-4 shrink-0 accent-primary"
                      checked={!isHidden(c.id)}
                      onChange={(e) => setChannelsHidden([c.id], !e.target.checked)}
                    />
                    <ChannelLogo
                      channelId={c.id}
                      name={c.name}
                      hasLogo={c.hasLogoData}
                      className="h-6 rounded"
                    />
                    <span className="truncate">{c.name}</span>
                  </label>
                </li>
              ))}
            </ul>
          </SettingsPanel>
        );
      })}
    </SettingsPage>
  );
};
