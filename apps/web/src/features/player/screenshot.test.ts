import { describe, expect, it } from 'vitest';
import {
  clipboardImageUnavailableReason,
  screenshotFileName,
  screenshotMessage,
} from './screenshot.ts';

describe('screenshotMessage', () => {
  it('コピーしないときは、保存したことだけを出す', () => {
    expect(screenshotMessage({ saved: true, copy: 'off' })).toBe(
      'スクリーンショットを保存しました',
    );
  });

  it('コピーできないときは、保存したことに理由を添えて出す', () => {
    expect(screenshotMessage({ saved: true, copy: 'unavailable', reason: '理由' })).toBe(
      'スクリーンショットを保存しました（コピーできません: 理由）',
    );
  });

  it('コピーも試したときは、保存とコピーの結果を合わせて出す', () => {
    expect(screenshotMessage({ saved: true, copy: 'copied' })).toBe(
      'スクリーンショットを保存し、クリップボードにコピーしました',
    );
    expect(screenshotMessage({ saved: true, copy: 'failed' })).toBe(
      'スクリーンショットを保存しました（クリップボードにはコピーできませんでした）',
    );
  });

  it('画像を作れなかったときは、保存したとは出さずに理由を出す', () => {
    const message = screenshotMessage({ saved: false, error: new Error('まだ映像が出ていません') });
    expect(message).toBe('スクリーンショットを撮れません: まだ映像が出ていません');
    expect(message).not.toMatch(/保存しました/);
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
