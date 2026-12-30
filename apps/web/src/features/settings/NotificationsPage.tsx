import {
  useDisablePush,
  useEnablePush,
  usePushEndpoint,
  useTestPush,
} from '../../api/kagami/push.ts';
import { CheckboxField } from '../../components/CheckboxField.tsx';
import { SettingsPage, SettingsPanel } from '../../components/SettingsPanel.tsx';
import { Button } from '../../components/ui/button.tsx';
import { t } from '../../i18n/index.ts';
import { type NotificationKind, notificationSetting } from '../../lib/notificationSetting.ts';
import { pushEnvironment, pushUnavailableReason } from '../../lib/pushSupport.ts';
import { useCurrentUser } from '../auth/currentUser.ts';

/** 通知の設定。この端末で受け取るかと、受け取る種類（アカウントに保存） */
export const NotificationsPage = () => (
  <SettingsPage title={t('notifications.title')}>
    <DevicePanel />
    <KindsPanel />
  </SettingsPage>
);

const DevicePanel = () => {
  const user = useCurrentUser();
  const reason = pushUnavailableReason(pushEnvironment());
  const endpoint = usePushEndpoint(user.id, reason === undefined);
  const enable = useEnablePush(user.id);
  const disable = useDisablePush();
  const test = useTestPush();
  const on = typeof endpoint.data === 'string';
  const pending = enable.isPending || disable.isPending;
  const error = enable.error ?? disable.error ?? test.error ?? endpoint.error;
  return (
    <SettingsPanel
      title={t('notifications.device')}
      footer={
        on ? (
          <>
            {test.isSuccess && (
              <span className="mr-auto text-sm text-muted-foreground">
                {t('notifications.test.sent')}
              </span>
            )}
            <Button
              variant="outline"
              disabled={test.isPending || pending}
              onClick={() => endpoint.data && test.mutate(endpoint.data)}
            >
              {t('notifications.test')}
            </Button>
            <Button
              variant="outline"
              disabled={pending}
              onClick={() => {
                enable.reset();
                test.reset();
                disable.mutate();
              }}
            >
              {t('notifications.disable')}
            </Button>
          </>
        ) : (
          <Button
            disabled={reason !== undefined || endpoint.isPending || pending}
            onClick={() => {
              disable.reset();
              test.reset();
              enable.mutate();
            }}
          >
            {t('notifications.enable')}
          </Button>
        )
      }
    >
      <p className="m-0 text-sm">
        {t(on ? 'notifications.device.on' : 'notifications.device.off')}
      </p>
      {reason && <p className="m-0 text-sm text-muted-foreground">{t(reason)}</p>}
      {error && <p className="error m-0">{error.message}</p>}
    </SettingsPanel>
  );
};

const KINDS = [
  ['recordFailed', 'notifications.recordFailed', 'notifications.recordFailed.description'],
  ['conflict', 'notifications.conflict', 'notifications.conflict.description'],
  ['storage', 'notifications.storage', 'notifications.storage.description'],
] as const satisfies readonly (readonly [NotificationKind, string, string])[];

const KindsPanel = () => {
  const isAdmin = useCurrentUser().role === 'admin';
  const kinds = notificationSetting.use();
  return (
    <SettingsPanel title={t('notifications.kinds')}>
      <p className="m-0 text-sm text-muted-foreground">
        {t(isAdmin ? 'notifications.kinds.admin' : 'notifications.kinds.member')}
      </p>
      {/* 容量の上限は管理者にだけ知らせる */}
      {KINDS.filter(([kind]) => isAdmin || kind !== 'storage').map(([kind, label, description]) => (
        <CheckboxField
          key={kind}
          label={t(label)}
          description={t(description)}
          checked={kinds[kind]}
          onChange={(value) => notificationSetting.set({ ...kinds, [kind]: value })}
        />
      ))}
    </SettingsPanel>
  );
};
