import { describe, expect, it } from 'vitest';
import type { User } from '../../api/kagami/auth.ts';
import { displayNameError, isLastAdmin, passwordError, userNameError } from './userRules.ts';

const user = (id: string, name: string, role: User['role']): User => ({
  id,
  name,
  displayName: name,
  avatarVersion: 0,
  role,
  createdAt: '2026-01-01T00:00:00Z',
});

describe('isLastAdmin', () => {
  it('管理者が 1 人だけならその人は最後の管理者', () => {
    const users = [user('a', 'alice', 'admin'), user('b', 'bob', 'user')];
    expect(isLastAdmin(users, 'a')).toBe(true);
    expect(isLastAdmin(users, 'b')).toBe(false);
  });

  it('管理者が 2 人いればどちらも最後ではない', () => {
    const users = [user('a', 'alice', 'admin'), user('b', 'bob', 'admin')];
    expect(isLastAdmin(users, 'a')).toBe(false);
  });
});

describe('passwordError', () => {
  it('8 バイト未満は断る', () => {
    expect(passwordError('1234567')).toBeDefined();
    expect(passwordError('12345678')).toBeUndefined();
  });

  it('server と同じく UTF-8 のバイト数で数える', () => {
    // 3 文字でも 9 バイト
    expect(passwordError('あいう')).toBeUndefined();
  });
});

describe('displayNameError', () => {
  it('空（ログイン名を出す）と 32 文字までは使える', () => {
    expect(displayNameError('')).toBeUndefined();
    expect(displayNameError('あ'.repeat(32))).toBeUndefined();
  });

  it('server と同じくコードポイントで数える', () => {
    // UTF-16 では 64 文字分だが 32 文字
    expect(displayNameError('😀'.repeat(32))).toBeUndefined();
    expect(displayNameError('😀'.repeat(33))).toBeDefined();
  });

  it('前後の空白は数えない', () => {
    expect(displayNameError(` ${'あ'.repeat(32)} `)).toBeUndefined();
  });

  it('33 文字以上・改行・タブを断る', () => {
    expect(displayNameError('あ'.repeat(33))).toBeDefined();
    expect(displayNameError('a\nb')).toBeDefined();
    expect(displayNameError('a\tb')).toBeDefined();
  });
});

describe('userNameError', () => {
  const users = [user('a', 'Alice', 'admin')];

  it('使える名前', () => {
    expect(userNameError('bob', users)).toBeUndefined();
    expect(userNameError('あ'.repeat(32), users)).toBeUndefined();
  });

  it('空・長すぎる・前後の空白・/ を断る', () => {
    expect(userNameError('', users)).toBeDefined();
    expect(userNameError('あ'.repeat(33), users)).toBeDefined();
    expect(userNameError(' bob', users)).toBeDefined();
    expect(userNameError('a/b', users)).toBeDefined();
  });

  it('大文字と小文字を区別せずに重なりを断る', () => {
    expect(userNameError('alice', users)).toBe('その名前はすでに使われています');
  });
});
