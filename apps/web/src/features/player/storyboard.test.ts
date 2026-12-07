import { describe, expect, it } from 'vitest';
import { recordedPreview } from './preview.ts';
import { type ReadyStoryboard, storyboardCell } from './storyboard.ts';

// 12 秒おきに 250 マス（10x10 が 2 枚と、5 行だけの 1 枚）
const board: ReadyStoryboard = {
  state: 'ready',
  step: 12,
  count: 250,
  sheets: 3,
  columns: 10,
  rows: 10,
  width: 192,
  height: 108,
};

describe('storyboardCell', () => {
  it('位置の秒数からマスを選ぶ', () => {
    expect(storyboardCell(board, 0)).toEqual({
      sheet: 0,
      column: 0,
      row: 0,
      columns: 10,
      sheetRows: 10,
    });
    // 1500 秒は 125 マス目 = 2 枚目の 25 マス目
    expect(storyboardCell(board, 1500)).toEqual({
      sheet: 1,
      column: 5,
      row: 2,
      columns: 10,
      sheetRows: 10,
    });
  });

  it('最後の 1 枚は使う行までにする', () => {
    expect(storyboardCell(board, 12 * 243)).toEqual({
      sheet: 2,
      column: 3,
      row: 4,
      columns: 10,
      sheetRows: 5,
    });
  });

  it('範囲の外は端のマスにする', () => {
    expect(storyboardCell(board, -5).sheet).toBe(0);
    expect(storyboardCell(board, 99_999)).toEqual({
      sheet: 2,
      column: 9,
      row: 4,
      columns: 10,
      sheetRows: 5,
    });
  });
});

describe('recordedPreview', () => {
  const storyboard = { videoFileId: 5, board, loaded: new Set([0]) };

  it('読み込み済みのスプライト画像から切り出す', () => {
    expect(recordedPreview(5, 30, 3000, storyboard)).toEqual({
      kind: 'sprite',
      url: '/api/play/preview/recorded/5/storyboard/0',
      sheet: 0,
      column: 2,
      row: 0,
      columns: 10,
      sheetRows: 10,
    });
  });

  it('まだ読み込んでいない画像や別の録画は、1 枚ずつの画像にする', () => {
    expect(recordedPreview(5, 1500, 3000, storyboard)).toEqual({
      kind: 'image',
      url: '/api/play/preview/recorded/5?position=1500',
    });
    expect(recordedPreview(6, 30, 3000, storyboard).kind).toBe('image');
    expect(recordedPreview(5, 30, 3000).kind).toBe('image');
  });
});
