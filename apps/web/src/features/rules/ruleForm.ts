import type { components } from '../../api/epgstation/schema';
import { t } from '../../i18n/index.ts';

type Schemas = components['schemas'];
export type RuleOption = Schemas['AddRuleOption'];
type SearchOption = Schemas['RuleSearchOption'];
type Genre = Schemas['Genre'];

export type KeywordTargets = { name: boolean; description: boolean; extended: boolean };

/** 画面で編集する項目。ここにない項目（保存先・エンコード・サブジャンルなど）は元のルールの値を引き継ぐ */
export type RuleForm = {
  keyword: string;
  keywordTargets: KeywordTargets;
  keyRegExp: boolean;
  keyCS: boolean;
  ignoreKeyword: string;
  ignoreTargets: KeywordTargets;
  ignoreKeyRegExp: boolean;
  ignoreKeyCS: boolean;
  /** 空なら全局 */
  channelIds: number[];
  /** 大分類のジャンル。空なら全ジャンル */
  genres: number[];
  /** 0x01（日）〜 0x40（土）のビットの組み合わせ */
  week: number;
  /** 時間帯。start と range の両方があるときだけ有効 */
  startHour: number | null;
  rangeHours: number | null;
  isFree: boolean;
  enable: boolean;
  allowEndLack: boolean;
  avoidDuplicate: boolean;
  /** 重複を避ける期間（日）。null なら無期限 */
  periodToAvoidDuplicate: number | null;
};

export const ALL_WEEK = 0x7f;

export const WEEKDAYS = [
  t('weekday.0'),
  t('weekday.1'),
  t('weekday.2'),
  t('weekday.3'),
  t('weekday.4'),
  t('weekday.5'),
  t('weekday.6'),
] as const;

/** ARIB STD-B10 の大分類（予備と拡張を除く） */
export const GENRES: { id: number; name: string }[] = [
  { id: 0x0, name: t('genre.0') },
  { id: 0x1, name: t('genre.1') },
  { id: 0x2, name: t('genre.2') },
  { id: 0x3, name: t('genre.3') },
  { id: 0x4, name: t('genre.4') },
  { id: 0x5, name: t('genre.5') },
  { id: 0x6, name: t('genre.6') },
  { id: 0x7, name: t('genre.7') },
  { id: 0x8, name: t('genre.8') },
  { id: 0x9, name: t('genre.9') },
  { id: 0xa, name: t('genre.10') },
  { id: 0xb, name: t('genre.11') },
  { id: 0xf, name: t('genre.15') },
];

const DEFAULT_TARGETS: KeywordTargets = { name: true, description: true, extended: false };

export const emptyRuleForm = (keyword = ''): RuleForm => ({
  keyword,
  keywordTargets: { ...DEFAULT_TARGETS },
  keyRegExp: false,
  keyCS: false,
  ignoreKeyword: '',
  ignoreTargets: { ...DEFAULT_TARGETS },
  ignoreKeyRegExp: false,
  ignoreKeyCS: false,
  channelIds: [],
  genres: [],
  week: ALL_WEEK,
  startHour: null,
  rangeHours: null,
  isFree: false,
  enable: true,
  allowEndLack: true,
  avoidDuplicate: false,
  periodToAvoidDuplicate: null,
});

const anyTarget = (t: KeywordTargets) => t.name || t.description || t.extended;

export const ruleToForm = (rule: RuleOption): RuleForm => {
  const s = rule.searchOption;
  const r = rule.reserveOption;
  const time = s.times?.[0];
  const keywordTargets = {
    name: !!s.name,
    description: !!s.description,
    extended: !!s.extended,
  };
  const ignoreTargets = {
    name: !!s.ignoreName,
    description: !!s.ignoreDescription,
    extended: !!s.ignoreExtended,
  };

  return {
    keyword: s.keyword ?? '',
    keywordTargets: anyTarget(keywordTargets) ? keywordTargets : { ...DEFAULT_TARGETS },
    keyRegExp: !!s.keyRegExp,
    keyCS: !!s.keyCS,
    ignoreKeyword: s.ignoreKeyword ?? '',
    ignoreTargets: anyTarget(ignoreTargets) ? ignoreTargets : { ...DEFAULT_TARGETS },
    ignoreKeyRegExp: !!s.ignoreKeyRegExp,
    ignoreKeyCS: !!s.ignoreKeyCS,
    channelIds: s.channelIds ?? [],
    genres: (s.genres ?? []).filter((g) => g.subGenre === undefined).map((g) => g.genre),
    week: time?.week ?? ALL_WEEK,
    startHour: time?.start ?? null,
    rangeHours: time?.range ?? null,
    isFree: !!s.isFree,
    enable: r.enable,
    allowEndLack: r.allowEndLack,
    avoidDuplicate: r.avoidDuplicate,
    periodToAvoidDuplicate: r.periodToAvoidDuplicate ?? null,
  };
};

/** 画面で扱わないサブジャンル指定。編集しても消さずに残す */
export const subGenresOf = (rule: RuleOption | undefined): Genre[] =>
  (rule?.searchOption.genres ?? []).filter((g) => g.subGenre !== undefined);

const KEYWORD_KEYS = ['keyword', 'keyCS', 'keyRegExp', 'name', 'description', 'extended'] as const;
const IGNORE_KEYS = [
  'ignoreKeyword',
  'ignoreKeyCS',
  'ignoreKeyRegExp',
  'ignoreName',
  'ignoreDescription',
  'ignoreExtended',
] as const;

export const formToSearchOption = (form: RuleForm, base?: RuleOption): SearchOption => {
  const option: SearchOption = { ...base?.searchOption };
  for (const key of [...KEYWORD_KEYS, ...IGNORE_KEYS]) delete option[key];

  const keyword = form.keyword.trim();
  if (keyword !== '') {
    const targets = anyTarget(form.keywordTargets) ? form.keywordTargets : DEFAULT_TARGETS;
    Object.assign(option, {
      keyword,
      keyCS: form.keyCS,
      keyRegExp: form.keyRegExp,
      ...targets,
    });
  }

  const ignoreKeyword = form.ignoreKeyword.trim();
  if (ignoreKeyword !== '') {
    const targets = anyTarget(form.ignoreTargets) ? form.ignoreTargets : DEFAULT_TARGETS;
    Object.assign(option, {
      ignoreKeyword,
      ignoreKeyCS: form.ignoreKeyCS,
      ignoreKeyRegExp: form.ignoreKeyRegExp,
      ignoreName: targets.name,
      ignoreDescription: targets.description,
      ignoreExtended: targets.extended,
    });
  }

  if (form.channelIds.length > 0) {
    option.channelIds = form.channelIds;
    delete option.GR;
    delete option.BS;
    delete option.CS;
    delete option.SKY;
  } else {
    delete option.channelIds;
  }

  const genres = [...form.genres.map((genre) => ({ genre })), ...subGenresOf(base)];
  if (genres.length > 0) option.genres = genres;
  else delete option.genres;

  const time: Schemas['SearchTime'] = { week: form.week };
  if (form.startHour !== null && form.rangeHours !== null) {
    time.start = form.startHour;
    time.range = form.rangeHours;
  }
  option.times = [time, ...(base?.searchOption.times?.slice(1) ?? [])];

  if (form.isFree) option.isFree = true;
  else delete option.isFree;

  return option;
};

export const formToRuleOption = (form: RuleForm, base?: RuleOption): RuleOption => {
  const reserveOption: RuleOption['reserveOption'] = {
    ...base?.reserveOption,
    enable: form.enable,
    allowEndLack: form.allowEndLack,
    avoidDuplicate: form.avoidDuplicate,
  };
  if (form.avoidDuplicate && form.periodToAvoidDuplicate !== null) {
    reserveOption.periodToAvoidDuplicate = form.periodToAvoidDuplicate;
  } else {
    delete reserveOption.periodToAvoidDuplicate;
  }

  return {
    ...base,
    isTimeSpecification: base?.isTimeSpecification ?? false,
    searchOption: formToSearchOption(form, base),
    reserveOption,
  };
};

/** 検索条件として何も指定していないか（全番組に一致してしまう） */
export const isEmptyCondition = (form: RuleForm): boolean =>
  form.keyword.trim() === '' && form.channelIds.length === 0 && form.genres.length === 0;

/** 保存できない理由。保存できるなら undefined */
export const ruleFormError = (form: RuleForm): string | undefined => {
  if (isEmptyCondition(form)) return t('ruleEdit.problem.noCondition');
  // 曜日がないと一致する番組がなく、ルールが何も録画しない
  if ((form.week & ALL_WEEK) === 0) return t('ruleEdit.problem.noWeekday');
  return undefined;
};

export const weekLabel = (week: number): string => {
  if ((week & ALL_WEEK) === ALL_WEEK) return t('ruleCondition.everyDay');
  const days = WEEKDAYS.filter((_, i) => week & (1 << i));
  return days.length === 0 ? t('ruleCondition.noDay') : days.join('・');
};

export const toggleWeekday = (week: number, index: number): number => week ^ (1 << index);

/** チェックされたら ids の末尾に足し、外されたら除く */
export const toggleId = (ids: readonly number[], id: number, checked: boolean): number[] =>
  checked ? [...ids, id] : ids.filter((x) => x !== id);

/** 一覧に出すルールの条件。放送局は指定がなければ「全局」、曜日・時間帯・除外キーワードは指定したときだけ出す */
export const ruleConditionLabels = (
  search: SearchOption,
  channelNames: ReadonlyMap<number, string>,
): string[] => {
  const time = search.times?.[0];
  return [
    search.channelIds?.map((id) => channelNames.get(id) ?? id).join('・') ||
      t('ruleCondition.allChannels'),
    time && time.week !== ALL_WEEK ? weekLabel(time.week) : undefined,
    time?.start !== undefined && time.range !== undefined
      ? t('ruleCondition.time', { start: time.start, range: time.range })
      : undefined,
    search.ignoreKeyword ? t('ruleCondition.ignore', { keyword: search.ignoreKeyword }) : undefined,
  ].filter((label) => label !== undefined);
};
