import { describe, expect, it } from 'vitest';
import { parseCommentAppearance } from './commentStyle.ts';

const DEFAULT = {
  opacity: 0.7,
  scale: 1,
  heatmap: true,
  colors: true,
  sizes: true,
  positions: true,
};

describe('parseCommentAppearance', () => {
  it('保存がなければ不透明度 0.7・等倍', () => {
    expect(parseCommentAppearance(null)).toEqual(DEFAULT);
  });

  it('保存した値を読み、範囲外は範囲に収める', () => {
    expect(parseCommentAppearance('{"opacity":0.5,"scale":1.5,"heatmap":false}')).toEqual({
      opacity: 0.5,
      scale: 1.5,
      heatmap: false,
      colors: true,
      sizes: true,
      positions: true,
    });
    expect(parseCommentAppearance('{"opacity":5,"scale":0}')).toEqual({
      opacity: 1,
      scale: 0.5,
      heatmap: true,
      colors: true,
      sizes: true,
      positions: true,
    });
  });

  it('色・大きさ・位置の指定を出すかを読む', () => {
    expect(parseCommentAppearance('{"colors":false,"sizes":false,"positions":false}')).toEqual({
      ...DEFAULT,
      colors: false,
      sizes: false,
      positions: false,
    });
  });

  it('前に保存した、コメントをずらす秒数は読まない', () => {
    expect(parseCommentAppearance('{"delay":5}')).toEqual(DEFAULT);
  });

  it('壊れていたら既定にする', () => {
    expect(parseCommentAppearance('{')).toEqual(DEFAULT);
    expect(parseCommentAppearance('{"opacity":"x"}')).toEqual(DEFAULT);
  });
});
