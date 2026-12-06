import { describe, expect, it } from 'vitest';
import { createCueSlot } from './nativeCaptions.ts';

type Cue = { start: number; end: number; text: string };

const setup = () => {
  const cues: Cue[] = [];
  const track = {
    addCue: (cue: Cue) => void cues.push(cue),
    removeCue: (cue: Cue) => void cues.splice(cues.indexOf(cue), 1),
  };
  const slot = createCueSlot(track, (start, end, text): Cue => ({ start, end, text }));
  return { cues, slot };
};

describe('createCueSlot', () => {
  it('字幕が変わったら前の cue を外して 1 つだけ出す', () => {
    const { cues, slot } = setup();
    slot.show('a', 10, 13, () => 'こんにちは');
    slot.show('b', 13, 15, () => 'さようなら');
    expect(cues).toEqual([{ start: 13, end: 15, text: 'さようなら' }]);
  });

  it('同じ字幕なら作り直さない', () => {
    const { cues, slot } = setup();
    const key = {};
    slot.show(key, 10, 13, () => 'こんにちは');
    const first = cues[0];
    slot.show(key, 10, 13, () => 'こんにちは');
    expect(cues).toHaveLength(1);
    expect(cues[0]).toBe(first);
  });

  it('同じ字幕なら文字にし直さない', () => {
    const { slot } = setup();
    let calls = 0;
    const text = () => {
      calls += 1;
      return 'こんにちは';
    };
    slot.show('a', 10, 13, text);
    slot.show('a', 10, 13, text);
    expect(calls).toBe(1);
  });

  it('cue を外せなくても、次の字幕は出せる', () => {
    const cues: Cue[] = [];
    const track = {
      addCue: (cue: Cue) => void cues.push(cue),
      removeCue: () => {
        throw new Error('NotFoundError');
      },
    };
    const slot = createCueSlot(track, (start, end, text): Cue => ({ start, end, text }));
    slot.show('a', 10, 13, () => 'こんにちは');
    slot.clear();
    slot.show('b', 13, 15, () => 'さようなら');
    expect(cues.at(-1)?.text).toBe('さようなら');
  });

  it('終わりが決まっていない字幕は、仮の長さで出す（Infinity は VTTCue に渡せない）', () => {
    const { cues, slot } = setup();
    slot.show('a', 10, Number.POSITIVE_INFINITY, () => '続く字幕');
    expect(Number.isFinite(cues[0]?.end)).toBe(true);
    expect(cues[0]?.end).toBeGreaterThan(10);
  });

  it('文字が空なら出さず、前の cue も消す', () => {
    const { cues, slot } = setup();
    slot.show('a', 10, 13, () => 'こんにちは');
    slot.show('b', 13, 15, () => '');
    expect(cues).toEqual([]);
  });

  it('clear で消す', () => {
    const { cues, slot } = setup();
    slot.show('a', 10, 13, () => 'こんにちは');
    slot.clear();
    slot.clear();
    expect(cues).toEqual([]);
  });
});
