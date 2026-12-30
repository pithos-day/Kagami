import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import { t } from '../../i18n/index.ts';
import {
  decodeKey,
  pushEnvironment,
  pushUnavailableReason,
  sameKey,
} from '../../lib/pushSupport.ts';
import { json, request } from './request.ts';

/** 通知（Web Push）の購読。ブラウザの購読と、server の登録の両方がそろうと届く */

const pushKey = ['push'] as const;

/** この端末で通知をオンにした人の ID。同じ端末で別の人がログインしても、勝手にオンにしない */
const OWNER_KEY = 'kagami.push.user';

type PushInfo = { publicKey: string; endpoints: string[] };

const fetchInfo = () => request<PushInfo>('/api/kagami/push');

const readOwner = () => {
  try {
    return localStorage.getItem(OWNER_KEY);
  } catch {
    return null;
  }
};

const register = (subscription: PushSubscription) =>
  request<void>('/api/kagami/push/subscription', json('PUT', subscription.toJSON()));

/** いまの server の鍵での購読。なければ作る（鍵が変わっていたら作り直す） */
const subscribe = async (publicKey: string) => {
  await navigator.serviceWorker.register('/sw.js');
  const { pushManager } = await navigator.serviceWorker.ready;
  const current = await pushManager.getSubscription();
  if (current && sameKey(current.options.applicationServerKey, publicKey)) return current;
  await current?.unsubscribe();
  return pushManager.subscribe({
    userVisibleOnly: true,
    applicationServerKey: decodeKey(publicKey),
  });
};

const currentSubscription = async () => {
  const registration = await navigator.serviceWorker.getRegistration('/');
  return (await registration?.pushManager.getSubscription()) ?? undefined;
};

/**
 * 通知をオンにしてある端末なら、server の登録を確かめて、なければ登録し直す
 * （ログアウトやパスワードの変更で server の登録は消え、ブラウザが購読を作り直すこともある）
 */
export const syncPush = async (userId: string) => {
  if (readOwner() !== userId) return;
  if (pushUnavailableReason(pushEnvironment()) || Notification.permission !== 'granted') return;
  const info = await fetchInfo();
  const subscription = await subscribe(info.publicKey);
  if (!info.endpoints.includes(subscription.endpoint)) await register(subscription);
};

/** この端末で通知を受け取っているか。受け取っていれば、その端末の endpoint */
export const usePushEndpoint = (userId: string, enabled: boolean) =>
  useQuery({
    queryKey: [...pushKey, userId],
    enabled,
    queryFn: async () => {
      // ログインし直した直後などは、登録を戻してから読む（戻せなければオフとして出す）
      await syncPush(userId).catch(() => {});
      const [info, subscription] = await Promise.all([fetchInfo(), currentSubscription()]);
      const on =
        readOwner() === userId &&
        subscription !== undefined &&
        info.endpoints.includes(subscription.endpoint);
      return on ? subscription.endpoint : null;
    },
  });

const usePushMutation = (fn: () => Promise<unknown>) => {
  const client = useQueryClient();
  return useMutation({
    mutationFn: fn,
    onSettled: () => client.invalidateQueries({ queryKey: pushKey }),
  });
};

export const useEnablePush = (userId: string) =>
  usePushMutation(async () => {
    // 押したときにだけ許可を求める
    if ((await Notification.requestPermission()) !== 'granted')
      throw new Error(t('notifications.error.permission'));
    const info = await fetchInfo();
    const subscription = await subscribe(info.publicKey).catch((e: unknown) => {
      throw new Error(t('notifications.error.subscribe', { reason: String(e) }));
    });
    await register(subscription);
    localStorage.setItem(OWNER_KEY, userId);
  });

export const useDisablePush = () =>
  usePushMutation(async () => {
    const subscription = await currentSubscription();
    if (subscription) {
      await request(
        '/api/kagami/push/subscription',
        json('DELETE', { endpoint: subscription.endpoint }),
      );
      await subscription.unsubscribe();
    }
    localStorage.removeItem(OWNER_KEY);
  });

export const useTestPush = () => {
  const client = useQueryClient();
  return useMutation({
    mutationFn: (endpoint: string) => request('/api/kagami/push/test', json('POST', { endpoint })),
    // 無効になっていた端末は server が登録から消すので、状態を取り直す
    onError: () => client.invalidateQueries({ queryKey: pushKey }),
  });
};
