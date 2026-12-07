import { describe, expect, it } from 'vitest';
import { type RecordedMeta, toggleFavorite } from './recorded.ts';

const meta: RecordedMeta = {
  owners: {},
  favorites: { '1': 2 },
  myFavorites: [],
  comments: {},
  progress: {},
  archives: {},
};

describe('toggleFavorite', () => {
  it('お気に入りにすると数が増え、自分の一覧に入る', () => {
    const next = toggleFavorite(meta, '1', true);
    expect(next.favorites['1']).toBe(3);
    expect(next.myFavorites).toEqual(['1']);
    expect(toggleFavorite(next, '1', true)).toBe(next);
  });

  it('外すと数が減り、0 なら消える', () => {
    const next = toggleFavorite({ ...meta, favorites: { '2': 1 }, myFavorites: ['2'] }, '2', false);
    expect(next.favorites).toEqual({});
    expect(next.myFavorites).toEqual([]);
  });
});
