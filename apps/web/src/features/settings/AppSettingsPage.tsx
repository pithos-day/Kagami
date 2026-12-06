import { SettingsPage } from '../../components/SettingsPanel.tsx';
import { t } from '../../i18n/index.ts';
import { HistorySettings } from './HistorySettings.tsx';
import { StorageSettings } from './StorageSettings.tsx';
import { NewUserSettings, UsersSettings } from './UsersSettings.tsx';

/** アプリの設定（管理者だけ）。すべてのユーザーに効く設定をまとめる */
export const AppSettingsPage = () => (
  <SettingsPage title={t('appSettings.title')} description={t('appSettings.description')}>
    <StorageSettings />
    <HistorySettings />
    <UsersSettings />
    <NewUserSettings />
  </SettingsPage>
);
