import { describe, expect, it } from 'vitest';
import { ruleKeyword } from './programName.ts';

describe('ruleKeyword', () => {
  it('記号と話数以降を除く', () => {
    expect(
      ruleKeyword(
        '追放された転生重騎士はゲーム知識で無双する#23◆スーパーアニメイズムTURBO[字][デ]',
      ),
    ).toBe('追放された転生重騎士はゲーム知識で無双する');
  });

  it('【】や（）の注記を除く', () => {
    expect(ruleKeyword('【連続テレビ小説】ばけばけ（50）[解][字]')).toBe('ばけばけ');
  });

  it('第N話以降を除く', () => {
    expect(ruleKeyword('ドラマ名 第3話「タイトル」')).toBe('ドラマ名');
  });
});
