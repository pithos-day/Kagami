import { describe, expect, it } from 'vitest';
import { epgErrorMessage } from './errors.ts';

const response = (status: number, statusText = '') => new Response(null, { status, statusText });

describe('epgErrorMessage', () => {
  it('Kagami の server のエラーには EPGStation: を付けない', () => {
    expect(epgErrorMessage({ error: '別のサイトからの操作は受け付けません' }, response(403))).toBe(
      '別のサイトからの操作は受け付けません',
    );
  });

  it('本文のない 403 は管理者だけができる操作として出す', () => {
    expect(epgErrorMessage(undefined, response(403, 'Forbidden'))).toBe(
      'この操作は管理者だけができます',
    );
  });

  it('EPGStation のエラーには EPGStation: を付ける', () => {
    expect(epgErrorMessage({ message: 'reserve error' }, response(500))).toBe(
      'EPGStation: reserve error',
    );
  });

  it('本文がなければステータスを出す', () => {
    expect(epgErrorMessage(undefined, response(502, 'Bad Gateway'))).toBe(
      'EPGStation: 502 Bad Gateway',
    );
  });
});
