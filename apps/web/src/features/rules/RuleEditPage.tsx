import { type ComponentProps, type ReactNode, useMemo, useState } from 'react';
import { Link, useNavigate, useParams, useSearchParams } from 'react-router';
import {
  useChannels,
  useRule,
  useSaveRule,
  useSearchPrograms,
} from '../../api/epgstation/queries.ts';
import { useRuleFolders, useSetRuleFolder } from '../../api/kagami/folders.ts';
import { ProgramList } from '../../components/ProgramList.tsx';
import { t } from '../../i18n/index.ts';
import { FOLDER_NAME_MAX, ruleFolderError, ruleFolderName } from '../../lib/folders.ts';
import { useDebounced } from '../../lib/useDebounced.ts';
import {
  emptyRuleForm,
  formToRuleOption,
  formToSearchOption,
  GENRES,
  isEmptyCondition,
  type KeywordTargets,
  type RuleForm,
  type RuleOption,
  ruleFormError,
  ruleToForm,
  subGenresOf,
  toggleId,
  toggleWeekday,
  WEEKDAYS,
} from './ruleForm.ts';

const START_HOURS = Array.from({ length: 24 }, (_, h) => h);
const RANGE_HOURS = Array.from({ length: 23 }, (_, i) => i + 1);

/** /reserves/rules/new と /reserves/rules/:ruleId。既存ルールは読み込みが終わってからフォームを作る */
export const RuleEditPage = () => {
  const params = useParams();
  const ruleId = params.ruleId === undefined ? undefined : Number(params.ruleId);
  const [searchParams] = useSearchParams();
  const rule = useRule(ruleId);
  const ruleFolders = useRuleFolders();

  if (ruleId === undefined) {
    return (
      <RuleEditor
        initial={emptyRuleForm(searchParams.get('keyword') ?? '')}
        initialFolder={NO_FOLDER}
      />
    );
  }
  if (rule.error) return <p className="page error">{rule.error.message}</p>;
  if (rule.isPending || ruleFolders.isPending)
    return <p className="page muted">{t('common.loading')}</p>;
  if (rule.data.isTimeSpecification) {
    return <p className="page">{t('ruleEdit.timeSpecified')}</p>;
  }
  // フォルダの指定が読めなかったときは、指定なしとして編集を始め、保存のときに上書きしない
  const folder = ruleFolders.data?.[ruleId];
  return (
    <RuleEditor
      ruleId={ruleId}
      base={rule.data}
      initial={ruleToForm(rule.data)}
      initialFolder={folder ? { enabled: true, name: folder.name } : NO_FOLDER}
      folderLoadError={ruleFolders.error?.message}
    />
  );
};

/** ルールの録画を入れるフォルダの指定。name が空ならキーワードを名前にする */
type FolderSetting = { enabled: boolean; name: string };

const NO_FOLDER: FolderSetting = { enabled: false, name: '' };

type EditorProps = {
  ruleId?: number;
  base?: RuleOption;
  initial: RuleForm;
  initialFolder: FolderSetting;
  folderLoadError?: string;
};

const RuleEditor = ({ ruleId, base, initial, initialFolder, folderLoadError }: EditorProps) => {
  const navigate = useNavigate();
  const channels = useChannels();
  const saveRule = useSaveRule();
  const setRuleFolder = useSetRuleFolder();
  const [form, setForm] = useState(initial);
  const [folder, setFolder] = useState(initialFolder);
  // 新しいルールを作ったあとにフォルダの指定だけ失敗したとき、保存し直しで同じルールをもう 1 つ作らないよう覚えておく
  const [savedRuleId, setSavedRuleId] = useState(ruleId);
  const update = (patch: Partial<RuleForm>) => setForm((prev) => ({ ...prev, ...patch }));

  const formError = ruleFormError(form) ?? ruleFolderError(folder, form.keyword);
  const folderPreview = folder.enabled ? ruleFolderName(folder.name, form.keyword) : undefined;
  const debouncedForm = useDebounced(form);
  const searchOption = useMemo(
    () => (isEmptyCondition(debouncedForm) ? undefined : formToSearchOption(debouncedForm, base)),
    [debouncedForm, base],
  );
  const preview = useSearchPrograms(searchOption);
  const hiddenSubGenres = subGenresOf(base).length;

  const saveFolder = async (id: number) => {
    // 読めなかった指定は上書きしない。変えていなければ送らない
    if (folderLoadError !== undefined) return;
    const unchanged =
      folder.enabled === initialFolder.enabled &&
      (!folder.enabled || folder.name.trim() === initialFolder.name.trim());
    if (unchanged && ruleId !== undefined) return;
    if (!folder.enabled && ruleId === undefined) return;
    await setRuleFolder.mutateAsync({
      ruleId: id,
      name: folder.enabled ? folder.name.trim() : null,
    });
  };

  const save = () =>
    saveRule.mutate(
      { ruleId: savedRuleId, rule: formToRuleOption(form, base) },
      {
        onSuccess: async (id) => {
          setSavedRuleId(id);
          try {
            await saveFolder(id);
          } catch {
            return; // setRuleFolder.error を出す
          }
          navigate('/reserves/rules');
        },
      },
    );

  return (
    <div className="page rule-edit">
      <form
        className="rule-form"
        onSubmit={(e) => {
          e.preventDefault();
          if (formError === undefined) save();
        }}
      >
        <div className="page-header">
          <h1>{ruleId === undefined ? t('rules.add') : t('ruleEdit.title')}</h1>
        </div>

        <Field label={t('ruleEdit.keyword')}>
          <input
            type="search"
            value={form.keyword}
            placeholder={t('ruleEdit.keyword.placeholder')}
            onChange={(e) => update({ keyword: e.target.value })}
          />
          <KeywordOptions
            targets={form.keywordTargets}
            regExp={form.keyRegExp}
            caseSensitive={form.keyCS}
            onChange={(targets, keyRegExp, keyCS) =>
              update({ keywordTargets: targets, keyRegExp, keyCS })
            }
          />
        </Field>

        <Field label={t('ruleEdit.ignoreKeyword')}>
          <input
            type="search"
            value={form.ignoreKeyword}
            placeholder={t('ruleEdit.ignoreKeyword.placeholder')}
            onChange={(e) => update({ ignoreKeyword: e.target.value })}
          />
          <KeywordOptions
            targets={form.ignoreTargets}
            regExp={form.ignoreKeyRegExp}
            caseSensitive={form.ignoreKeyCS}
            onChange={(targets, ignoreKeyRegExp, ignoreKeyCS) =>
              update({ ignoreTargets: targets, ignoreKeyRegExp, ignoreKeyCS })
            }
          />
        </Field>

        <Field label={t('ruleEdit.channels')} hint={t('ruleEdit.channels.hint')}>
          <div className="chips">
            {channels.data?.map((channel) => (
              <Chip
                key={channel.id}
                checked={form.channelIds.includes(channel.id)}
                onChange={(checked) =>
                  update({ channelIds: toggleId(form.channelIds, channel.id, checked) })
                }
              >
                {channel.name}
              </Chip>
            ))}
          </div>
        </Field>

        <Field
          label={t('ruleEdit.genres')}
          hint={
            hiddenSubGenres > 0
              ? t('ruleEdit.genres.hiddenSub', { count: hiddenSubGenres })
              : t('ruleEdit.genres.hint')
          }
        >
          <div className="chips">
            {GENRES.map((genre) => (
              <Chip
                key={genre.id}
                checked={form.genres.includes(genre.id)}
                onChange={(checked) => update({ genres: toggleId(form.genres, genre.id, checked) })}
              >
                {genre.name}
              </Chip>
            ))}
          </div>
        </Field>

        <Field label={t('ruleEdit.time')}>
          <div className="chips">
            {WEEKDAYS.map((day, i) => (
              <Chip
                key={day}
                checked={(form.week & (1 << i)) !== 0}
                onChange={() => update({ week: toggleWeekday(form.week, i) })}
              >
                {day}
              </Chip>
            ))}
          </div>
          <div className="inline-fields">
            <select
              value={form.startHour ?? ''}
              onChange={(e) => {
                const startHour = e.target.value === '' ? null : Number(e.target.value);
                update({
                  startHour,
                  rangeHours: startHour === null ? null : (form.rangeHours ?? 1),
                });
              }}
            >
              <option value="">{t('ruleEdit.time.any')}</option>
              {START_HOURS.map((h) => (
                <option key={h} value={h}>
                  {t('ruleEdit.time.from', { h })}
                </option>
              ))}
            </select>
            {form.startHour !== null && (
              <select
                value={form.rangeHours ?? 1}
                onChange={(e) => update({ rangeHours: Number(e.target.value) })}
              >
                {RANGE_HOURS.map((h) => (
                  <option key={h} value={h}>
                    {t('ruleEdit.time.range', { h })}
                  </option>
                ))}
              </select>
            )}
          </div>
        </Field>

        <Field label={t('ruleEdit.reserve')}>
          <Check checked={form.enable} onChange={(enable) => update({ enable })}>
            {t('ruleEdit.enable')}
          </Check>
          <Check checked={form.allowEndLack} onChange={(allowEndLack) => update({ allowEndLack })}>
            {t('ruleEdit.allowEndLack')}
          </Check>
          <Check checked={form.isFree} onChange={(isFree) => update({ isFree })}>
            {t('ruleEdit.isFree')}
          </Check>
          <Check
            checked={form.avoidDuplicate}
            onChange={(avoidDuplicate) => update({ avoidDuplicate })}
          >
            {t('ruleEdit.avoidDuplicate')}
          </Check>
          {form.avoidDuplicate && (
            <div className="inline-fields indent">
              <input
                type="number"
                min={1}
                value={form.periodToAvoidDuplicate ?? ''}
                placeholder={t('ruleEdit.avoidDuplicate.unlimited')}
                onChange={(e) =>
                  update({
                    periodToAvoidDuplicate: e.target.value === '' ? null : Number(e.target.value),
                  })
                }
              />
              {t('ruleEdit.avoidDuplicate.days')}
            </div>
          )}
        </Field>

        <Field label={t('folder.label')} hint={t('ruleEdit.folder.hint')}>
          {folderLoadError && <p className="error">{folderLoadError}</p>}
          <Check
            checked={folder.enabled}
            onChange={(enabled) => setFolder((prev) => ({ ...prev, enabled }))}
          >
            {t('ruleEdit.folder.enable')}
          </Check>
          {folder.enabled && (
            <div className="inline-fields indent">
              <input
                type="text"
                value={folder.name}
                maxLength={FOLDER_NAME_MAX}
                placeholder={form.keyword.trim() || t('folder.name')}
                aria-label={t('folder.name')}
                onChange={(e) => setFolder((prev) => ({ ...prev, name: e.target.value }))}
              />
              {folderPreview && folder.name.trim() === '' && (
                <span className="muted">
                  {t('ruleEdit.folder.preview', { name: folderPreview })}
                </span>
              )}
            </div>
          )}
        </Field>

        {saveRule.error && <p className="error">{saveRule.error.message}</p>}
        {setRuleFolder.error && (
          <p className="error">
            {t('ruleEdit.folder.saveFailed', { error: setRuleFolder.error.message })}
          </p>
        )}
        <div className="form-actions">
          <Link to="/reserves/rules" className="button">
            {t('ruleEdit.cancel')}
          </Link>
          <button
            type="submit"
            className="primary"
            disabled={formError !== undefined || saveRule.isPending || setRuleFolder.isPending}
          >
            {t('common.save')}
          </button>
        </div>
        {formError && <p className="muted">{formError}</p>}
      </form>

      <section className="rule-preview">
        <h2>
          {t('ruleEdit.preview')}
          {preview.data && (
            <span className="muted">
              {' '}
              {t('ruleEdit.preview.count', { count: preview.data.length })}
            </span>
          )}
          {preview.isFetching && <span className="muted"> {t('common.searching')}</span>}
        </h2>
        {preview.error && <p className="error">{preview.error.message}</p>}
        <MatchedPrograms hasCondition={searchOption !== undefined} programs={preview.data} />
      </section>
    </div>
  );
};

/** 条件に一致した番組の一覧。条件がまだないとき、一致する番組がないときは、その説明 */
const MatchedPrograms = ({
  hasCondition,
  programs,
}: {
  hasCondition: boolean;
  programs: ComponentProps<typeof ProgramList>['programs'] | undefined;
}) => {
  if (!hasCondition) {
    return <p className="muted">{t('ruleEdit.preview.noCondition')}</p>;
  }
  if (programs?.length === 0) return <p className="muted">{t('ruleEdit.preview.empty')}</p>;
  return programs ? <ProgramList programs={programs} /> : null;
};

const Field = ({
  label,
  hint,
  children,
}: {
  label: string;
  hint?: string;
  children: ReactNode;
}) => (
  <fieldset className="field">
    <legend>{label}</legend>
    {hint && <p className="field-hint">{hint}</p>}
    {children}
  </fieldset>
);

const Check = ({
  checked,
  onChange,
  children,
}: {
  checked: boolean;
  onChange: (checked: boolean) => void;
  children: ReactNode;
}) => (
  <label className="check">
    <input type="checkbox" checked={checked} onChange={(e) => onChange(e.target.checked)} />
    {children}
  </label>
);

const Chip = ({
  checked,
  onChange,
  children,
}: {
  checked: boolean;
  onChange: (checked: boolean) => void;
  children: ReactNode;
}) => (
  <label className="chip">
    <input type="checkbox" checked={checked} onChange={(e) => onChange(e.target.checked)} />
    {children}
  </label>
);

const KeywordOptions = ({
  targets,
  regExp,
  caseSensitive,
  onChange,
}: {
  targets: KeywordTargets;
  regExp: boolean;
  caseSensitive: boolean;
  onChange: (targets: KeywordTargets, regExp: boolean, caseSensitive: boolean) => void;
}) => (
  <div className="inline-fields">
    <Check
      checked={targets.name}
      onChange={(name) => onChange({ ...targets, name }, regExp, caseSensitive)}
    >
      {t('ruleEdit.target.name')}
    </Check>
    <Check
      checked={targets.description}
      onChange={(description) => onChange({ ...targets, description }, regExp, caseSensitive)}
    >
      {t('ruleEdit.target.description')}
    </Check>
    <Check
      checked={targets.extended}
      onChange={(extended) => onChange({ ...targets, extended }, regExp, caseSensitive)}
    >
      {t('ruleEdit.target.extended')}
    </Check>
    <Check checked={regExp} onChange={(value) => onChange(targets, value, caseSensitive)}>
      {t('ruleEdit.regExp')}
    </Check>
    <Check checked={caseSensitive} onChange={(value) => onChange(targets, regExp, value)}>
      {t('ruleEdit.caseSensitive')}
    </Check>
  </div>
);
