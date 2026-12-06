import { describe, expect, it } from 'vitest';
import {
  clipboardImageUnavailableReason,
  screenshotFileName,
  screenshotMessage,
} from './screenshot.ts';

describe('screenshotMessage', () => {
  it('コピーしないときは、保存したときに出す', () => {
    expect(screenshotMessage({ step: 'saved', copying: false })).toBe(
      'スクリーンショットを保存しました',
    );
  });

  it('コピーできないときは、保存したときに理由を添えて出す', () => {
    expect(screenshotMessage({ step: 'saved', copying: false, unavailable: '理由' })).toBe(
      'スクリーンショットを保存しました（コピーできません: 理由）',
    );
  });

  it('コピーも始めたときは、保存では出さずにコピーの結果で出す', () => {
    expect(screenshotMessage({ step: 'saved', copying: true })).toBeUndefined();
    expect(screenshotMessage({ step: 'copied' })).toBe(
      'スクリーンショットを保存し、クリップボードにコピーしました',
    );
    expect(screenshotMessage({ step: 'copyFailed' })).toBe(
      'スクリーンショットを保存しました（クリップボードにはコピーできませんでした）',
    );
  });

  it('画像を作れなかったときは理由を出す', () => {
    expect(
      screenshotMessage({ step: 'captureFailed', error: new Error('まだ映像が出ていません') }),
    ).toBe('スクリーンショットを撮れません: まだ映像が出ていません');
  });
});

describe('screenshotFileName', () => {
  it('撮った日時をファイル名にする', () => {
    expect(screenshotFileName(new Date(2026, 11, 6, 9, 5, 7))).toBe(
      'screenshot-20261206-090507.png',
    );
  });
});

describe('clipboardImageUnavailableReason', () => {
  const ok = { isSecureContext: true, hasClipboardItem: true, hasClipboardWrite: true };

  it('HTTPS で対応したブラウザならコピーできる', () => {
    expect(clipboardImageUnavailableReason(ok)).toBeUndefined();
  });

  it('HTTP で開いているときはその理由を返す', () => {
    expect(clipboardImageUnavailableReason({ ...ok, isSecureContext: false })).toMatch(/HTTPS/);
  });

  it('ブラウザが対応していなければその理由を返す', () => {
    expect(clipboardImageUnavailableReason({ ...ok, hasClipboardItem: false })).toMatch(/対応/);
  });
});
