import { describe, expect, it } from 'vitest';
import { parseNotificationKinds } from './notificationSetting.ts';
import { decodeKey, isIOS, pushUnavailableReason, sameKey } from './pushSupport.ts';

const available = { secure: true, supported: true, ios: false, permission: 'default' } as const;

describe('pushUnavailableReason', () => {
  it('使えるときは理由がない', () => {
    expect(pushUnavailableReason(available)).toBeUndefined();
    expect(pushUnavailableReason({ ...available, permission: 'granted' })).toBeUndefined();
  });

  it('HTTP では、ほかの理由より先に HTTPS が要ると知らせる', () => {
    expect(pushUnavailableReason({ ...available, secure: false, supported: false })).toBe(
      'notifications.unavailable.insecure',
    );
  });

  it('iPhone では、ホーム画面に追加すれば使えると知らせる', () => {
    expect(pushUnavailableReason({ ...available, supported: false, ios: true })).toBe(
      'notifications.unavailable.ios',
    );
    expect(pushUnavailableReason({ ...available, supported: false })).toBe(
      'notifications.unavailable.browser',
    );
  });

  it('ブラウザで断っていれば、許可が要ると知らせる', () => {
    expect(pushUnavailableReason({ ...available, permission: 'denied' })).toBe(
      'notifications.unavailable.denied',
    );
  });
});

describe('isIOS', () => {
  it('Mac と名乗る iPad を見分ける', () => {
    const mac = 'Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) AppleWebKit/605.1.15';
    expect(isIOS(mac, 5)).toBe(true);
    expect(isIOS(mac, 0)).toBe(false);
    expect(isIOS('Mozilla/5.0 (iPhone; CPU iPhone OS 18_0 like Mac OS X)', 5)).toBe(true);
    expect(isIOS('Mozilla/5.0 (Linux; Android 16)', 5)).toBe(false);
  });
});

describe('sameKey', () => {
  it('base64url の鍵と、購読に残っている鍵を比べる', () => {
    expect(decodeKey('-_8')).toEqual(new Uint8Array([251, 255]));
    expect(sameKey(new Uint8Array([251, 255]).buffer, '-_8')).toBe(true);
    expect(sameKey(new Uint8Array([251, 254]).buffer, '-_8')).toBe(false);
    expect(sameKey(null, '-_8')).toBe(false);
  });
});

describe('parseNotificationKinds', () => {
  it('保存していない種類は受け取る', () => {
    const all = { recordFailed: true, conflict: true, storage: true };
    expect(parseNotificationKinds(null)).toEqual(all);
    expect(parseNotificationKinds('{"conflict":false}')).toEqual({ ...all, conflict: false });
    expect(parseNotificationKinds('{"conflict":"no"}')).toEqual(all);
    expect(parseNotificationKinds('null')).toEqual(all);
    expect(parseNotificationKinds('{')).toEqual(all);
  });
});
