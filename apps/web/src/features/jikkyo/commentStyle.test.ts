import { describe, expect, it } from 'vitest';
import { clampDelay, parseCommentAppearance } from './commentStyle.ts';

const DEFAULT = { opacity: 0.7, scale: 1, delay: 0, heatmap: true };

describe('parseCommentAppearance', () => {
  it('保存がなければ不透明度 0.7・等倍・ずらさない', () => {
    expect(parseCommentAppearance(null)).toEqual(DEFAULT);
  });

  it('保存した値を読み、範囲外は範囲に収める', () => {
    expect(
      parseCommentAppearance('{"opacity":0.5,"scale":1.5,"delay":-2.5,"heatmap":false}'),
    ).toEqual({
      opacity: 0.5,
      scale: 1.5,
      delay: -2.5,
      heatmap: false,
    });
    expect(parseCommentAppearance('{"opacity":5,"scale":0,"delay":99}')).toEqual({
      opacity: 1,
      scale: 0.5,
      delay: 30,
      heatmap: true,
    });
  });

  it('壊れていたら既定にする', () => {
    expect(parseCommentAppearance('{')).toEqual(DEFAULT);
    expect(parseCommentAppearance('{"opacity":"x"}')).toEqual(DEFAULT);
  });
});

describe('clampDelay', () => {
  it('±30 秒に収め、数でなければ 0', () => {
    expect(clampDelay(-45)).toBe(-30);
    expect(clampDelay(3)).toBe(3);
    expect(clampDelay(Number.NaN)).toBe(0);
  });
});
