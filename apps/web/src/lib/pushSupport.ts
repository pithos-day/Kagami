import type { MessageKey } from '../i18n/index.ts';

type PushEnvironment = {
  /** HTTPS（か localhost）で開いているか */
  secure: boolean;
  /** Service Worker と Push API が使えるか */
  supported: boolean;
  /** iPhone・iPad か */
  ios: boolean;
  permission: NotificationPermission | undefined;
};

/** この端末で通知を受け取れない理由（受け取れれば undefined） */
export const pushUnavailableReason = (env: PushEnvironment): MessageKey | undefined => {
  if (!env.secure) return 'notifications.unavailable.insecure';
  // iOS は、ホーム画面に追加したアイコンから開いたときだけ Push API がある
  if (!env.supported)
    return env.ios ? 'notifications.unavailable.ios' : 'notifications.unavailable.browser';
  if (env.permission === 'denied') return 'notifications.unavailable.denied';
  return undefined;
};

/** iPadOS の Safari は Mac と名乗るので、タッチの数で見分ける */
export const isIOS = (userAgent: string, maxTouchPoints: number) =>
  /iPhone|iPad|iPod/.test(userAgent) || (/Macintosh/.test(userAgent) && maxTouchPoints > 1);

/** いま開いているブラウザの状態 */
export const pushEnvironment = (): PushEnvironment => ({
  secure: window.isSecureContext,
  supported: 'serviceWorker' in navigator && 'PushManager' in window && 'Notification' in window,
  ios: isIOS(navigator.userAgent, navigator.maxTouchPoints),
  permission: 'Notification' in window ? Notification.permission : undefined,
});

/** server の公開鍵（base64url）を、ブラウザの購読に渡す形にする */
export const decodeKey = (key: string): Uint8Array<ArrayBuffer> =>
  Uint8Array.from(atob(key.replaceAll('-', '+').replaceAll('_', '/')), (c) => c.charCodeAt(0));

/** 購読したときの鍵が、いまの server の鍵と同じか（server のデータを作り直すと変わる） */
export const sameKey = (current: ArrayBuffer | null | undefined, key: string) => {
  if (!current) return false;
  const a = new Uint8Array(current);
  const b = decodeKey(key);
  return a.length === b.length && a.every((v, i) => v === b[i]);
};
