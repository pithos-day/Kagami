import ts from 'typescript';
import { describe, expect, it } from 'vitest';

/** src の中のソース。キーは ../features/... の形 */
const SOURCES = import.meta.glob<string>(
  ['../**/*.{ts,tsx}', '!../**/*.{test,d}.{ts,tsx}', '!./**'],
  {
    query: '?raw',
    import: 'default',
    eager: true,
  },
);
const JAPANESE = /[\p{Script=Hiragana}\p{Script=Katakana}\p{Script=Han}]/u;

/** 開発者向けのログ（console.*）の中か。画面に出ないので日本語のままでよい */
const inConsole = (node: ts.Node): boolean => {
  for (let n: ts.Node | undefined = node; n; n = n.parent) {
    if (ts.isCallExpression(n) && /^console\./.test(n.expression.getText())) return true;
  }
  return false;
};

/** コードの中に直接書かれた日本語（コメントは除く）。行番号と文字列を返す */
const hardcoded = (file: string, code: string) => {
  const source = ts.createSourceFile(file, code, ts.ScriptTarget.Latest, true);
  const found: string[] = [];
  const visit = (node: ts.Node) => {
    const text =
      ts.isStringLiteralLike(node) || ts.isJsxText(node) || ts.isTemplateLiteralToken(node)
        ? node.text
        : undefined;
    if (text !== undefined && JAPANESE.test(text) && !inConsole(node)) {
      const { line } = source.getLineAndCharacterOfPosition(node.getStart());
      found.push(`${file}:${line + 1} ${text.trim()}`);
    }
    ts.forEachChild(node, visit);
  };
  visit(source);
  return found;
};

describe('画面の文言', () => {
  it('文字列・テンプレート・JSX の日本語を見つけ、コメントとログは見つけない', () => {
    const code = [
      '// コメント',
      "const a = 'あ';",
      // biome-ignore lint/suspicious/noTemplateCurlyInString: 調べる側のコードの例
      'const b = `い${a}う`;',
      'const c = <p title="え">お{/* か */}</p>;',
      "console.warn('き');",
      "const d = '・';",
    ].join('\n');
    expect(hardcoded('x.tsx', code)).toEqual([
      'x.tsx:2 あ',
      'x.tsx:3 い',
      'x.tsx:3 う',
      'x.tsx:4 え',
      'x.tsx:4 お',
    ]);
  });

  it('日本語は ja.ts にだけ書く（t() で呼び出す）', () => {
    const files = Object.entries(SOURCES);
    expect(files.length).toBeGreaterThan(100);
    expect(files.flatMap(([file, code]) => hardcoded(file, code))).toEqual([]);
  });
});
