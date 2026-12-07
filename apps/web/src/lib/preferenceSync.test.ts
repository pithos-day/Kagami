import { describe, expect, it } from 'vitest';
import { planSync } from './preferenceSync.ts';

const keys = ['kagami.theme', 'kagami.captions', 'kagami.comments', 'kagami.player.clock'];

describe('planSync', () => {
  it('server の値を優先し、server にない項目はブラウザの値を送る', () => {
    const plan = planSync(
      keys,
      { 'kagami.theme': 'dark', 'kagami.captions': 'on' },
      { 'kagami.theme': 'light', 'kagami.captions': 'on', 'kagami.comments': 'off' },
      new Set(),
    );
    expect(plan).toEqual({
      // 同じ値（captions）は置き換えない
      apply: [['kagami.theme', 'dark']],
      // ブラウザにも値がない項目（clock）は送らない
      push: [['kagami.comments', 'off']],
    });
  });

  it('この画面で変えてまだ送っていない項目は触らない', () => {
    const plan = planSync(
      keys,
      { 'kagami.theme': 'dark' },
      { 'kagami.theme': 'light', 'kagami.comments': 'on' },
      new Set(['kagami.theme', 'kagami.comments']),
    );
    expect(plan).toEqual({ apply: [], push: [] });
  });
});
