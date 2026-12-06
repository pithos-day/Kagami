import { describe, expect, it } from 'vitest';
import { clipboardImageUnavailableReason, screenshotFileName } from './screenshot.ts';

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
