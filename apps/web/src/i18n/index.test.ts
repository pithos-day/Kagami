import { describe, expect, it } from 'vitest';
import { format, t } from './index.ts';

describe('format', () => {
  it('プレースホルダを置き換える', () => {
    expect(format('{name} の実況', { name: 'TBS' })).toBe('TBS の実況');
  });

  it('値のないプレースホルダは残す', () => {
    expect(format('{a} と {b}', { a: 1 })).toBe('1 と {b}');
  });
});

describe('t', () => {
  it('キーから文言を引く', () => {
    expect(t('nav.home')).toBe('ホーム');
    expect(t('comments.source', { name: 'テレビ朝日' })).toBe('テレビ朝日の実況（NX-Jikkyo）');
  });
});
