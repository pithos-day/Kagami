import { describe, expect, it } from 'vitest';
import {
  clipboardImageUnavailableReason,
  screenshotFileName,
  screenshotMessage,
  toFramePoint,
  videoContentRect,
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

describe('videoContentRect', () => {
  it('横長の枠では左右に黒い帯ができる', () => {
    expect(videoContentRect({ left: 0, top: 0, width: 2000, height: 900 }, 1600, 900)).toEqual({
      left: 200,
      top: 0,
      width: 1600,
      height: 900,
    });
  });

  it('縦長の枠では上下に黒い帯ができる', () => {
    expect(videoContentRect({ left: 10, top: 0, width: 800, height: 600 }, 1920, 1080)).toEqual({
      left: 10,
      top: 75,
      width: 800,
      height: 450,
    });
  });
});

describe('toFramePoint', () => {
  it('画面の位置を映像の画素の位置に直す', () => {
    const content = { left: 200, top: 0, width: 960, height: 540 };
    expect(toFramePoint(content, { width: 1920, height: 1080 }, 680, 270)).toEqual({
      x: 960,
      y: 540,
      scale: 2,
    });
  });
});
