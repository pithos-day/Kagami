import { describe, expect, it } from 'vitest';
import {
  FOLDER_NAME_MAX,
  folderCounts,
  folderNameError,
  folderPageIds,
  ruleFolderError,
  ruleFolderName,
} from './folders.ts';

const folders = [
  { id: 'a', name: 'アニメ' },
  { id: 'b', name: 'News' },
];

describe('folderNameError', () => {
  it('空・長すぎる・改行を含む名前は断る', () => {
    expect(folderNameError('  ', folders)).toBeDefined();
    expect(folderNameError('あ'.repeat(FOLDER_NAME_MAX + 1), folders)).toBeDefined();
    expect(folderNameError('あ'.repeat(FOLDER_NAME_MAX), folders)).toBeUndefined();
    expect(folderNameError('a\nb', folders)).toBeDefined();
  });

  it('同じ名前は大文字と小文字を区別せずに断る。名前を変えるときは自分を除く', () => {
    expect(folderNameError(' news ', folders)).toBe('同じ名前のフォルダがあります。');
    expect(folderNameError('NEWS', folders, 'b')).toBeUndefined();
    expect(folderNameError('アニメ', folders, 'b')).toBeDefined();
    expect(folderNameError('ドラマ', folders)).toBeUndefined();
  });
});

describe('ruleFolderName', () => {
  it('名前がなければキーワードを使う', () => {
    expect(ruleFolderName(' ドラマ ', 'ニュース')).toBe('ドラマ');
    expect(ruleFolderName('', ' ニュース ')).toBe('ニュース');
    expect(ruleFolderName('', '')).toBeUndefined();
    expect(ruleFolderName('', 'あ'.repeat(100))).toBe('あ'.repeat(FOLDER_NAME_MAX));
  });
});

describe('ruleFolderError', () => {
  it('指定しないときは何も言わない', () => {
    expect(ruleFolderError({ enabled: false, name: '' }, '')).toBeUndefined();
  });

  it('キーワードも名前もなければ断る', () => {
    expect(ruleFolderError({ enabled: true, name: '' }, '')).toBeDefined();
    expect(ruleFolderError({ enabled: true, name: '' }, 'ニュース')).toBeUndefined();
    expect(ruleFolderError({ enabled: true, name: 'その他' }, '')).toBeUndefined();
  });

  it('入れた名前が長すぎれば断る', () => {
    expect(ruleFolderError({ enabled: true, name: 'あ'.repeat(65) }, 'x')).toBeDefined();
  });
});

describe('folderCounts / folderPageIds', () => {
  const recorded = { '1': 'a', '5': 'a', '3': 'b', '9': 'a' };

  it('フォルダごとの数', () => {
    expect(folderCounts(recorded)).toEqual(
      new Map([
        ['a', 3],
        ['b', 1],
      ]),
    );
  });

  it('ID の大きい順に並べてページに分ける', () => {
    expect(folderPageIds(recorded, 'a', 0, 2)).toEqual({ ids: [9, 5], total: 3 });
    expect(folderPageIds(recorded, 'a', 1, 2)).toEqual({ ids: [1], total: 3 });
    expect(folderPageIds(recorded, 'c', 0, 2)).toEqual({ ids: [], total: 0 });
  });
});
