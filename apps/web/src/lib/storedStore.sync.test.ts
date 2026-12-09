import { readdirSync, readFileSync } from 'node:fs';
import { join } from 'node:path';
import { describe, expect, it } from 'vitest';
import { syncedStores } from './storedStore.ts';

const src = join(import.meta.dirname, '..');
const preferencesGo = join(src, '../../server/internal/store/preferences.go');

/** src の中で、アカウントにも保存する設定（sync: true）を作っているファイル */
const syncingFiles = (dir: string): string[] =>
  readdirSync(dir, { withFileTypes: true }).flatMap((e) => {
    const path = join(dir, e.name);
    if (e.isDirectory()) return syncingFiles(path);
    if (!/\.tsx?$/.test(e.name) || /\.test\.tsx?$/.test(e.name)) return [];
    return readFileSync(path, 'utf8').includes('sync: true') ? [path] : [];
  });

describe('アカウントに保存する設定', () => {
  it('どれも server が保存してよい項目にある（ないと保存のたびに断られる）', async () => {
    const files = syncingFiles(src).filter((f) => !f.endsWith('storedStore.ts'));
    for (const f of files) await import(f);
    const keys = syncedStores().map((s) => s.key);
    expect(keys.length).toBeGreaterThan(0);
    const allowed = new Set(
      [...readFileSync(preferencesGo, 'utf8').matchAll(/^\t"([^"]+)":/gm)].map((m) => m[1]),
    );
    expect(keys.filter((k) => !allowed.has(k))).toEqual([]);
  });
});
