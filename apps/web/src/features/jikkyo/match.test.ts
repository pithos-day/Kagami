import { describe, expect, it } from 'vitest';
import { findJikkyoChannel, type JikkyoChannel, normalizeTitle, onAirJikkyo } from './match.ts';

const at = (hhmm: string) => Date.parse(`2026-12-04T${hhmm}:00+09:00`);
const program = (title: string, start: string, end: string) => ({
  title,
  start_at: `2026-12-04T${start}:00+09:00`,
  end_at: `2026-12-04T${end}:00+09:00`,
});

// 2026/12/4 朝の実データから
const channels: JikkyoChannel[] = [
  {
    id: 'jk1',
    name: 'NHK総合',
    program_present: program('あさイチ プレミアムトーク 仲野太賀', '08:15', '09:55'),
    program_following: program('みんなの体操', '09:55', '10:00'),
  },
  {
    id: 'jk4',
    name: '日本テレビ',
    program_present: program(
      'DayDay.【年末増加！自転車危険運転…飲酒で免許停止▽絶品ご当地うどん】',
      '09:00',
      '10:25',
    ),
    program_following: null,
  },
  {
    id: 'jk7',
    name: 'テレビ東京',
    program_present: program('なないろ日和！プラス', '09:11', '09:21'),
    program_following: program('Mナビ', '09:21', '09:30'),
  },
  {
    id: 'jk8',
    name: 'フジテレビ',
    program_present: program(
      'ノンストップ！▼12月火災が最多モバ充原因も増加▼イ・ジョンソクデパ地下巡り',
      '09:00',
      '11:30',
    ),
    program_following: null,
  },
  {
    id: 'jk101',
    name: 'NHK BS',
    program_present: program('[再]ダークサイドミステリー', '09:00', '10:00'),
    program_following: null,
  },
];

const gr = (name: string, start: string, end: string) => ({
  name,
  startAt: at(start),
  endAt: at(end),
  channelType: 'GR',
});

describe('normalizeTitle', () => {
  it('全角・半角と番組の属性の記号をそろえる', () => {
    expect(normalizeTitle('あさイチ　プレミアムトーク　仲野太賀[字]')).toBe(
      normalizeTitle('あさイチ プレミアムトーク 仲野太賀'),
    );
    expect(normalizeTitle('ＤａｙＤａｙ．')).toBe('dayday.');
  });
});

describe('findJikkyoChannel', () => {
  it('同時に放送しているネット番組なら、キー局の実況を選ぶ', () => {
    expect(
      findJikkyoChannel(gr('あさイチ　プレミアムトーク　仲野太賀[字]', '08:15', '09:55'), channels)
        ?.id,
    ).toBe('jk1');
  });

  it('局ごとに副題が違っても、番組名と開始時刻が同じなら同じ番組とみなす', () => {
    const local = gr(
      'ＤａｙＤａｙ．【福士蒼汰＆志田彩良▽レインボー北海道道の駅▽週末天気】[字]',
      '09:00',
      '10:25',
    );
    expect(findJikkyoChannel(local, channels)?.id).toBe('jk4');
  });

  it('地方で終わりが早くても、始まりが同じなら同じ番組とみなす', () => {
    const local = gr(
      'ノンストップ！▼１２月火災が最多モバ充原因も増加▼イ・ジョンソクデパ地下巡り[字]',
      '09:00',
      '11:25',
    );
    expect(findJikkyoChannel(local, channels)?.id).toBe('jk8');
  });

  it('地方独自の番組には実況がない', () => {
    expect(
      findJikkyoChannel(
        gr('テレショップ  おいしい習慣でスムーズな毎日を！', '09:00', '09:30'),
        channels,
      ),
    ).toBeUndefined();
  });

  it('同じ番組名でも、開始時刻が違えば（遅れネット）流さない', () => {
    expect(
      findJikkyoChannel(gr('なないろ日和！プラス', '10:30', '10:40'), channels),
    ).toBeUndefined();
  });

  it('NX-Jikkyo の番組情報の切り替えが遅れていても、次の番組と比べて見つける', () => {
    expect(findJikkyoChannel(gr('Mナビ', '09:21', '09:30'), channels)?.id).toBe('jk7');
  });

  it('地上波と BS は混ぜない', () => {
    const bs = { ...gr('あさイチ プレミアムトーク 仲野太賀', '08:15', '09:55'), channelType: 'BS' };
    expect(findJikkyoChannel(bs, channels)).toBeUndefined();
    const nhkBs = { ...gr('[再]ダークサイドミステリー', '09:00', '10:00'), channelType: 'BS' };
    expect(findJikkyoChannel(nhkBs, channels)?.id).toBe('jk101');
  });
});

describe('onAirJikkyo', () => {
  const watching = {
    name: 'みんなの体操',
    startAt: at('09:55'),
    endAt: at('10:00'),
    channelType: 'GR',
  };
  const nhk = (force: number | null | undefined): JikkyoChannel[] => [
    {
      id: 'jk1',
      name: 'NHK総合',
      program_present: program('みんなの体操', '09:55', '10:00'),
      program_following: null,
      force,
    },
  ];

  it('実況の一覧がまだないときは分からないので何も返さない', () => {
    expect(onAirJikkyo(watching, undefined)).toBeUndefined();
  });

  it('実況がない番組は無効', () => {
    expect(onAirJikkyo({ ...watching, name: '地方の番組' }, nhk(5))).toEqual({
      available: false,
    });
  });

  it('実況がある番組は勢いを返し、100 以上なら目立たせる', () => {
    expect(onAirJikkyo(watching, nhk(42))).toEqual({ available: true, force: 42, hot: false });
    expect(onAirJikkyo(watching, nhk(100))).toEqual({ available: true, force: 100, hot: true });
  });

  it('勢いが取れないときは null', () => {
    expect(onAirJikkyo(watching, nhk(null))).toEqual({ available: true, force: null, hot: false });
    expect(onAirJikkyo(watching, nhk(undefined))).toEqual({
      available: true,
      force: null,
      hot: false,
    });
  });
});
