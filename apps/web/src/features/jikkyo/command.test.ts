import { describe, expect, it } from 'vitest';
import { parseCommand } from './command.ts';

describe('parseCommand', () => {
  it('何も指定がなければ白・流れる・中くらい', () => {
    expect(parseCommand('184')).toEqual({ color: '#ffffff', position: 'naka', size: 'medium' });
    expect(parseCommand(undefined)).toEqual({ color: '#ffffff', position: 'naka', size: 'medium' });
  });

  it('色・位置・大きさを読む', () => {
    expect(parseCommand('184 ue red big')).toEqual({
      color: '#ff0000',
      position: 'ue',
      size: 'big',
    });
    expect(parseCommand('shita small #12ABef')).toEqual({
      color: '#12abef',
      position: 'shita',
      size: 'small',
    });
  });

  it('知らないコマンドは無視する', () => {
    expect(parseCommand('184 invisible ender')).toEqual({
      color: '#ffffff',
      position: 'naka',
      size: 'medium',
    });
  });
});
