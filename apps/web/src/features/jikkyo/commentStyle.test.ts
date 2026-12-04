import { describe, expect, it } from 'vitest';
import { parseCommentAppearance } from './commentStyle.ts';

describe('parseCommentAppearance', () => {
  it('保存がなければ不透明度 0.7・等倍', () => {
    expect(parseCommentAppearance(null)).toEqual({ opacity: 0.7, scale: 1 });
  });

  it('保存した値を読み、範囲外は範囲に収める', () => {
    expect(parseCommentAppearance('{"opacity":0.5,"scale":1.5}')).toEqual({
      opacity: 0.5,
      scale: 1.5,
    });
    expect(parseCommentAppearance('{"opacity":5,"scale":0}')).toEqual({ opacity: 1, scale: 0.5 });
  });

  it('壊れていたら既定にする', () => {
    expect(parseCommentAppearance('{')).toEqual({ opacity: 0.7, scale: 1 });
    expect(parseCommentAppearance('{"opacity":"x"}')).toEqual({ opacity: 0.7, scale: 1 });
  });
});
