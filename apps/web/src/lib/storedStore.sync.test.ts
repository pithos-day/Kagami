import { describe, expect, it } from 'vitest';
import preferencesGo from '../../../server/internal/store/preferences.go?raw';
import { syncedStores } from './storedStore.ts';

/** src のモジュールの中身と、読み込むための関数 */
const sources = import.meta.glob<string>(['../**/*.{ts,tsx}', '!../**/*.test.{ts,tsx}'], {
  query: '?raw',
  import: 'default',
  eager: true,
});
const modules = import.meta.glob(['../**/*.{ts,tsx}', '!../**/*.test.{ts,tsx}']);

describe('アカウントに保存する設定', () => {
  it('どれも server が保存してよい項目にある（ないと保存のたびに断られる）', async () => {
    // アカウントにも保存する設定（sync: true）を作っているモジュールを読み込む
    for (const [path, source] of Object.entries(sources)) {
      if (source.includes('sync: true') && !path.endsWith('/storedStore.ts'))
        await modules[path]?.();
    }
    const keys = syncedStores().map((s) => s.key);
    expect(keys.length).toBeGreaterThan(0);
    const allowed = new Set([...preferencesGo.matchAll(/^\t"([^"]+)":/gm)].map((m) => m[1]));
    expect(keys.filter((k) => !allowed.has(k))).toEqual([]);
  });
});
