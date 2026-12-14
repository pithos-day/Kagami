import { describe, expect, it } from 'vitest';
import { tvPreferenceKeys } from '../../lib/settingDefaults.ts';
import { tvPreferenceStores } from './tvPreferences.ts';

describe('tvPreferenceStores', () => {
  it('TV の外観設定のどの項目も、同じキーのプレイヤーの設定に入れる', () => {
    for (const key of tvPreferenceKeys) expect(tvPreferenceStores[key].key).toBe(key);
  });
});
