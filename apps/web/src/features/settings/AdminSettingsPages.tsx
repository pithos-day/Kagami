import { SettingsPage } from '../../components/SettingsPanel.tsx';
import { t } from '../../i18n/index.ts';
import { CmSettings } from './CmSettings.tsx';
import { EncodingSettings } from './EncodingSettings.tsx';
import { HistorySettings } from './HistorySettings.tsx';
import { LiveThumbnailSettings } from './LiveThumbnailSettings.tsx';
import { StorageSettings } from './StorageSettings.tsx';
import { NewUserSettings, UsersSettings } from './UsersSettings.tsx';

/** 管理者だけが変える、すべてのユーザーに効く設定のページ */

export const StoragePage = () => (
  <SettingsPage title={t('appSettings.storage')}>
    <StorageSettings />
  </SettingsPage>
);

export const HistorySettingsPage = () => (
  <SettingsPage title={t('appSettings.history')}>
    <HistorySettings />
  </SettingsPage>
);

export const OnAirSettingsPage = () => (
  <SettingsPage title={t('appSettings.onAir')}>
    <LiveThumbnailSettings />
  </SettingsPage>
);

export const EncodingPage = () => (
  <SettingsPage title={t('appSettings.encoding')}>
    <EncodingSettings />
  </SettingsPage>
);

export const CmSettingsPage = () => (
  <SettingsPage title={t('appSettings.cm')}>
    <CmSettings />
  </SettingsPage>
);

export const UsersPage = () => (
  <SettingsPage title={t('appSettings.users')}>
    <UsersSettings />
    <NewUserSettings />
  </SettingsPage>
);
