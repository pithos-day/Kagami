import { describe, expect, it } from 'vitest';
import { commentsControl } from './commentsControl.ts';

describe('commentsControl', () => {
  const onChange = () => {};

  it('流せるときは出どころを label に入れる', () => {
    expect(commentsControl(true, onChange, { available: true, label: '出どころ' })).toEqual({
      value: true,
      onChange,
      label: '出どころ',
      disabledReason: undefined,
    });
  });

  it('流せないときは理由を disabledReason に入れる', () => {
    expect(commentsControl(false, onChange, { available: false, reason: '理由' })).toEqual({
      value: false,
      onChange,
      label: undefined,
      disabledReason: '理由',
    });
  });
});
