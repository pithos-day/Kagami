import { useExperimentalSettings } from '../../api/kagami/experimental.ts';
import { CheckboxField } from '../../components/CheckboxField.tsx';
import { SettingsPage, SettingsPanel } from '../../components/SettingsPanel.tsx';
import { t } from '../../i18n/index.ts';
import { experimentalShowBlocked } from '../../lib/experimental.ts';
import { useIsAdmin } from '../auth/currentUser.ts';
import { showExperimentalSetting } from '../experimental/useExperimental.ts';
import { ExperimentalSettings } from './ExperimentalSettings.tsx';

/**
 * 試験的な機能の設定。上に全員の設定（自分の画面に表示するか）、
 * 下に見出しを分けて管理者向けの設定（アプリ全体で有効にするか）を出す
 */
export const ExperimentalPage = () => {
  const isAdmin = useIsAdmin();
  return (
    <SettingsPage title={t('settings.experimental')} description={t('experimental.description')}>
      <ShowSetting isAdmin={isAdmin} />
      {isAdmin && (
        <>
          <h2 className="m-0 mt-2 text-lg font-semibold">{t('experimental.admin')}</h2>
          <ExperimentalSettings />
        </>
      )}
    </SettingsPage>
  );
};

/** 「試験的な機能を表示する」の説明。選べないときは、その理由 */
const showDescription = (blocked: ReturnType<typeof experimentalShowBlocked>) => {
  if (blocked === 'admin') return t('experimental.show.disabledAdmin');
  if (blocked === 'user') return t('experimental.show.disabled');
  return t('experimental.show.description');
};

/**
 * 試験的な機能を表示するか。管理者がアプリ全体で有効にしていなければ選べないようにして、理由を出す。
 * アプリの設定がまだ読めていないときは止めない
 */
const ShowSetting = ({ isAdmin }: { isAdmin: boolean }) => {
  const settings = useExperimentalSettings();
  const show = showExperimentalSetting.use();
  const blocked = experimentalShowBlocked(settings.data?.enabled, isAdmin);
  const description = showDescription(blocked);
  return (
    <SettingsPanel title={t('experimental.display')}>
      <CheckboxField
        label={t('experimental.show')}
        description={description}
        checked={show && !blocked}
        disabled={blocked !== undefined}
        onChange={showExperimentalSetting.set}
      />
    </SettingsPanel>
  );
};
