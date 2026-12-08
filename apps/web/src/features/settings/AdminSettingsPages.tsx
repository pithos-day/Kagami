import { SettingsPage } from '../../components/SettingsPanel.tsx';
import { t } from '../../i18n/index.ts';
import { CmSettings } from './CmSettings.tsx';
import { EncodingSettings } from './EncodingSettings.tsx';
import { ExperimentalSettings } from './ExperimentalSettings.tsx';
import { HistorySettings } from './HistorySettings.tsx';
import { StorageSettings } from './StorageSettings.tsx';
import { NewUserSettings, UsersSettings } from './UsersSettings.tsx';

/** 管理者だけが変える、すべてのユーザーに効く設定のページ */

export const StoragePage = () => (
  <SettingsPage title={t('appSettings.storage')} description={t('appSettings.storage.description')}>
    <StorageSettings />
  </SettingsPage>
);

export const HistorySettingsPage = () => (
  <SettingsPage title={t('appSettings.history')} description={t('appSettings.history.description')}>
    <HistorySettings />
  </SettingsPage>
);

export const EncodingPage = () => (
  <SettingsPage
    title={t('appSettings.encoding')}
    description={t('appSettings.encoding.description')}
  >
    <EncodingSettings />
  </SettingsPage>
);

export const CmSettingsPage = () => (
  <SettingsPage title={t('appSettings.cm')} description={t('appSettings.cm.description')}>
    <CmSettings />
  </SettingsPage>
);

export const UsersPage = () => (
  <SettingsPage title={t('appSettings.users')} description={t('appSettings.users.page')}>
    <UsersSettings />
    <NewUserSettings />
  </SettingsPage>
);

export const ExperimentalPage = () => (
  <SettingsPage
    title={t('appSettings.experimental')}
    description={t('appSettings.experimental.description')}
  >
    <ExperimentalSettings />
  </SettingsPage>
);
