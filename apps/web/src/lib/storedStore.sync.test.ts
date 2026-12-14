import { describe, expect, it } from 'vitest';
import preferencesGo from '../../../server/internal/store/preferences.go?raw';
import tvGo from '../../../server/internal/store/tv.go?raw';
import { settingDefaults, tvPreferenceKeys } from './settingDefaults.ts';
import { syncedStores } from './storedStore.ts';

/** src のモジュールの中身と、読み込むための関数 */
const sources = import.meta.glob<string>(['../**/*.{ts,tsx}', '!../**/*.test.{ts,tsx}'], {
  query: '?raw',
  import: 'default',
  eager: true,
});
const modules = import.meta.glob(['../**/*.{ts,tsx}', '!../**/*.test.{ts,tsx}']);

/** アカウントにも保存する設定（sync: true）を作っているモジュールを読み込む */
const loadSyncedStores = async () => {
  for (const [path, source] of Object.entries(sources)) {
    if (source.includes('sync: true') && !path.endsWith('/storedStore.ts')) await modules[path]?.();
  }
  return syncedStores();
};

describe('アカウントに保存する設定', () => {
  it('どれも server が保存してよい項目にある（ないと保存のたびに断られる）', async () => {
    const keys = (await loadSyncedStores()).map((s) => s.key);
    expect(keys.length).toBeGreaterThan(0);
    const allowed = new Set([...preferencesGo.matchAll(/^\t"([^"]+)":/gm)].map((m) => m[1]));
    expect(keys.filter((k) => !allowed.has(k))).toEqual([]);
  });

  it('保存された値がなければ、settingDefaults の既定になる', async () => {
    for (const store of await loadSyncedStores()) {
      expect(Object.keys(settingDefaults), store.key).toContain(store.key);
      expect(store.get(), store.key).toEqual(
        settingDefaults[store.key as keyof typeof settingDefaults],
      );
    }
  });
});

describe('TV の外観設定', () => {
  it('server が TV に保存してよい項目と同じで、どれもアカウントに保存する設定', async () => {
    const synced = (await loadSyncedStores()).map((s) => s.key);
    const block = tvGo.match(/var tvPreferenceKeys = map\[string\]bool\{([^}]*)\}/)?.[1] ?? '';
    const allowed = [...block.matchAll(/"([^"]+)":/g)].map((m) => m[1]);
    expect([...tvPreferenceKeys].sort()).toEqual(allowed.sort());
    expect(tvPreferenceKeys.filter((k) => !synced.includes(k))).toEqual([]);
  });
});
