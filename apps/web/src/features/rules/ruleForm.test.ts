import { describe, expect, it } from 'vitest';
import {
  ALL_WEEK,
  emptyRuleForm,
  formToRuleOption,
  isEmptyCondition,
  type RuleForm,
  type RuleOption,
  ruleConditionLabels,
  ruleFormError,
  ruleToForm,
  toggleId,
  toggleWeekday,
  weekLabel,
} from './ruleForm.ts';

describe('formToRuleOption', () => {
  it('キーワードだけの新規ルールは番組名と概要を対象にする', () => {
    const option = formToRuleOption(emptyRuleForm(' ニュース '));
    expect(option).toEqual({
      isTimeSpecification: false,
      searchOption: {
        keyword: 'ニュース',
        keyCS: false,
        keyRegExp: false,
        name: true,
        description: true,
        extended: false,
        times: [{ week: ALL_WEEK }],
      },
      reserveOption: { enable: true, allowEndLack: true, avoidDuplicate: false },
    });
  });

  it('対象を全部外したキーワードは番組名と概要に戻す', () => {
    const form = emptyRuleForm('a');
    form.keywordTargets = { name: false, description: false, extended: false };
    const { searchOption } = formToRuleOption(form);
    expect(searchOption.name).toBe(true);
    expect(searchOption.description).toBe(true);
  });

  it('時間帯は開始と長さの両方があるときだけ入れる', () => {
    const form: RuleForm = {
      ...emptyRuleForm('a'),
      week: 0b0000010,
      startHour: 23,
      rangeHours: null,
    };
    expect(formToRuleOption(form).searchOption.times).toEqual([{ week: 0b0000010 }]);
    form.rangeHours = 2;
    expect(formToRuleOption(form).searchOption.times).toEqual([
      { week: 0b0000010, start: 23, range: 2 },
    ]);
  });

  it('重複回避の期間は重複回避が有効なときだけ入れる', () => {
    const form: RuleForm = { ...emptyRuleForm('a'), periodToAvoidDuplicate: 7 };
    expect(formToRuleOption(form).reserveOption.periodToAvoidDuplicate).toBeUndefined();
    form.avoidDuplicate = true;
    expect(formToRuleOption(form).reserveOption.periodToAvoidDuplicate).toBe(7);
  });

  it('画面で扱わない項目は元のルールから引き継ぐ', () => {
    const base: RuleOption = {
      isTimeSpecification: false,
      searchOption: {
        keyword: 'old',
        name: true,
        GR: true,
        durationMin: 1800,
        genres: [{ genre: 7 }, { genre: 3, subGenre: 1 }],
        times: [{ week: ALL_WEEK }, { week: 1, start: 0, range: 3 }],
      },
      reserveOption: { enable: true, allowEndLack: true, avoidDuplicate: false, tags: [1] },
      saveOption: { directory: 'anime' },
      encodeOption: { mode1: 'H.264', isDeleteOriginalAfterEncode: false },
    };
    const form = ruleToForm(base);
    expect(form.genres).toEqual([7]);

    const option = formToRuleOption({ ...form, keyword: 'new', genres: [5] }, base);
    expect(option.saveOption).toEqual({ directory: 'anime' });
    expect(option.encodeOption).toEqual(base.encodeOption);
    expect(option.reserveOption.tags).toEqual([1]);
    expect(option.searchOption).toMatchObject({
      keyword: 'new',
      GR: true,
      durationMin: 1800,
      genres: [{ genre: 5 }, { genre: 3, subGenre: 1 }],
      times: [{ week: ALL_WEEK }, { week: 1, start: 0, range: 3 }],
    });
  });

  it('放送局を選ぶと放送波の指定を外し、キーワードを消すと関連項目も消す', () => {
    const base = formToRuleOption(emptyRuleForm('a'));
    base.searchOption.GR = true;
    const form = { ...ruleToForm(base), keyword: '', channelIds: [3269004112] };
    const { searchOption } = formToRuleOption(form, base);
    expect(searchOption.channelIds).toEqual([3269004112]);
    expect(searchOption.GR).toBeUndefined();
    expect(searchOption.keyword).toBeUndefined();
    expect(searchOption.name).toBeUndefined();
  });
});

describe('ruleToForm', () => {
  it('formToRuleOption と往復しても変わらない', () => {
    const form = {
      ...emptyRuleForm('アニメ'),
      ignoreKeyword: '再放送',
      channelIds: [1, 2],
      genres: [7],
      week: 0b1000001,
      startHour: 22,
      rangeHours: 4,
      isFree: true,
      avoidDuplicate: true,
      periodToAvoidDuplicate: 30,
    };
    expect(ruleToForm(formToRuleOption(form))).toEqual(form);
  });
});

describe('isEmptyCondition', () => {
  it('キーワード・放送局・ジャンルのどれもなければ空', () => {
    expect(isEmptyCondition(emptyRuleForm())).toBe(true);
    expect(isEmptyCondition({ ...emptyRuleForm(), genres: [7] })).toBe(false);
  });
});

describe('ruleFormError', () => {
  it('条件が空なら保存できない', () => {
    expect(ruleFormError(emptyRuleForm())).toBe(
      'キーワード・放送局・ジャンルのどれかを指定してください。',
    );
  });

  it('曜日を全部外したら保存できない', () => {
    expect(ruleFormError({ ...emptyRuleForm('ニュース'), week: 0 })).toBe(
      '曜日を 1 つ以上選んでください。',
    );
  });

  it('条件があり曜日が 1 つでもあれば保存できる', () => {
    expect(ruleFormError(emptyRuleForm('ニュース'))).toBeUndefined();
    expect(ruleFormError({ ...emptyRuleForm('ニュース'), week: 0b10 })).toBeUndefined();
  });
});

describe('weekLabel / toggleWeekday', () => {
  it('曜日を表示用にまとめる', () => {
    expect(weekLabel(ALL_WEEK)).toBe('毎日');
    expect(weekLabel(0b1000001)).toBe('日・土');
    expect(weekLabel(toggleWeekday(0, 1))).toBe('月');
  });
});

describe('toggleId', () => {
  it('チェックされたら末尾に足し、外されたら除く', () => {
    expect(toggleId([3, 1], 2, true)).toEqual([3, 1, 2]);
    expect(toggleId([3, 1, 2], 1, false)).toEqual([3, 2]);
  });
});

describe('ruleConditionLabels', () => {
  const channelNames = new Map([[1, 'NHK']]);

  it('放送局の指定がなければ「全局」だけを出す', () => {
    expect(ruleConditionLabels({}, channelNames)).toEqual(['全局']);
  });

  it('放送局・曜日・時間帯・除外キーワードを並べる。名前の分からない放送局は ID を出す', () => {
    expect(
      ruleConditionLabels(
        {
          channelIds: [1, 2],
          times: [{ week: 0b1000001, start: 20, range: 3 }],
          ignoreKeyword: '再放送',
        },
        channelNames,
      ),
    ).toEqual(['NHK・2', '日・土', '20時から3時間', '除外: 再放送']);
  });

  it('毎日なら曜日は出さない', () => {
    expect(ruleConditionLabels({ times: [{ week: ALL_WEEK }] }, channelNames)).toEqual(['全局']);
  });
});
