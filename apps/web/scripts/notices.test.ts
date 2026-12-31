import { mkdirSync, mkdtempSync, rmSync, writeFileSync } from 'node:fs';
import { tmpdir } from 'node:os';
import path from 'node:path';
import { afterEach, beforeEach, describe, expect, it } from 'vitest';
import { collectPackageNotices, isRedistributable, renderNotices } from './notices.ts';

describe('isRedistributable', () => {
  it('OR はどれか、AND はすべてが許可されていればよい', () => {
    expect(isRedistributable('MIT')).toBe(true);
    expect(isRedistributable('(GPL-3.0 OR MIT)')).toBe(true);
    expect(isRedistributable('GPL-3.0 AND MIT')).toBe(false);
    expect(isRedistributable('Unknown')).toBe(false);
  });
});

describe('collectPackageNotices', () => {
  let dir: string;
  beforeEach(() => {
    dir = mkdtempSync(path.join(tmpdir(), 'kagami-notices-'));
  });
  afterEach(() => rmSync(dir, { recursive: true }));

  const pkg = (name: string, license: string, files: Record<string, string>) => {
    const at = path.join(dir, name);
    mkdirSync(at);
    for (const [file, text] of Object.entries(files)) writeFileSync(path.join(at, file), text);
    return { [license]: [{ name, versions: ['1.0.0'], paths: [at], license }] };
  };

  it('ライセンスの全文と NOTICE を読む', () => {
    const [entry] = collectPackageNotices(
      pkg('a', 'Apache-2.0', { 'LICENSE.md': '全文', NOTICE: '表示', 'README.md': '説明' }),
    );
    expect(entry).toMatchObject({ name: 'a', licenseText: '全文', noticeText: '表示' });
  });

  it('全文がなければ補い、補うものもなければ失敗する', () => {
    const report = pkg('b', 'MIT', {});
    expect(collectPackageNotices(report, { 'b@1.0.0': '補った' })[0]?.licenseText).toBe('補った');
    expect(() => collectPackageNotices(report, { 'b@0.9.0': '古い' })).toThrow('b@1.0.0');
  });

  it('確かめていないライセンスがあれば失敗する', () => {
    expect(() => collectPackageNotices(pkg('c', 'GPL-3.0', { LICENSE: '全文' }))).toThrow(
      'GPL-3.0',
    );
  });
});

describe('renderNotices', () => {
  it('名前の順に並べ、同じものは 1 つにする', () => {
    const entry = (name: string) => ({ name, version: '1', license: 'MIT', licenseText: 'x\r\n' });
    const text = renderNotices([entry('b'), entry('a'), entry('b')]);
    expect(text.match(/^[ab] 1$/gm)).toEqual(['a 1', 'b 1']);
    expect(text).not.toContain('\r');
  });
});
