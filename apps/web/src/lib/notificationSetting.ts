import { settingDefaults } from './settingDefaults.ts';
import { createStoredStore } from './storedStore.ts';

/** 通知の種類（server の notify.go と同じ） */
export type NotificationKind = 'recordFailed' | 'conflict' | 'storage';
export type NotificationKinds = Record<NotificationKind, boolean>;

/** 保存された値を読む。足りない種類や壊れた値は既定にする */
export const parseNotificationKinds = (stored: string | null): NotificationKinds => {
  const kinds = { ...settingDefaults['kagami.notifications'] };
  if (stored === null) return kinds;
  try {
    const saved = JSON.parse(stored) as Partial<Record<NotificationKind, unknown>> | null;
    for (const kind of Object.keys(kinds) as NotificationKind[]) {
      const value = saved?.[kind];
      if (typeof value === 'boolean') kinds[kind] = value;
    }
  } catch {
    // 壊れていれば既定のまま
  }
  return kinds;
};

/** 受け取る通知の種類。server が送る前に見るので、アカウントに保存する */
export const notificationSetting = createStoredStore(
  'kagami.notifications',
  parseNotificationKinds,
  JSON.stringify,
  { sync: true },
);
