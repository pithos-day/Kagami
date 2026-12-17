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
  if (rule.isPending || ruleFolders.isPending) return <p className="page muted">読み込み中…</p>;
  if (rule.data.isTimeSpecification) {
    return <p className="page">時刻指定のルールは EPGStation の画面で編集してください。</p>;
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
          <h1>{ruleId === undefined ? 'ルールを追加' : 'ルールを編集'}</h1>
        </div>

        <Field label="キーワード">
          <input
            type="search"
            value={form.keyword}
            placeholder="番組名や出演者など"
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

        <Field label="除外キーワード">
          <input
            type="search"
            value={form.ignoreKeyword}
            placeholder="再放送 など"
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

        <Field label="放送局" hint="選ばなければ全局">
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
          label="ジャンル"
          hint={
            hiddenSubGenres > 0
              ? `選ばなければ全ジャンル。ほかにサブジャンルの指定が ${hiddenSubGenres} 件あります（そのまま残します）`
              : '選ばなければ全ジャンル'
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

        <Field label="曜日・時間帯">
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
              <option value="">時間帯の指定なし</option>
              {START_HOURS.map((h) => (
                <option key={h} value={h}>
                  {h} 時から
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
                    {h} 時間
                  </option>
                ))}
              </select>
            )}
          </div>
        </Field>

        <Field label="予約の設定">
          <Check checked={form.enable} onChange={(enable) => update({ enable })}>
            ルールを有効にする
          </Check>
          <Check checked={form.allowEndLack} onChange={(allowEndLack) => update({ allowEndLack })}>
            末尾切れを許可する
          </Check>
          <Check checked={form.isFree} onChange={(isFree) => update({ isFree })}>
            無料放送だけにする
          </Check>
          <Check
            checked={form.avoidDuplicate}
            onChange={(avoidDuplicate) => update({ avoidDuplicate })}
          >
            録画済みの番組と同じものは予約しない
          </Check>
          {form.avoidDuplicate && (
            <div className="inline-fields indent">
              <input
                type="number"
                min={1}
                value={form.periodToAvoidDuplicate ?? ''}
                placeholder="無期限"
                onChange={(e) =>
                  update({
                    periodToAvoidDuplicate: e.target.value === '' ? null : Number(e.target.value),
                  })
                }
              />
              日以内に録画したもの
            </div>
          )}
        </Field>

        <Field
          label="フォルダ"
          hint="このルールで録画した番組を、録画一覧のフォルダに入れます。フォルダがなければ作ります"
        >
          {folderLoadError && <p className="error">{folderLoadError}</p>}
          <Check
            checked={folder.enabled}
            onChange={(enabled) => setFolder((prev) => ({ ...prev, enabled }))}
          >
            フォルダに入れる
          </Check>
          {folder.enabled && (
            <div className="inline-fields indent">
              <input
                type="text"
                value={folder.name}
                maxLength={FOLDER_NAME_MAX}
                placeholder={form.keyword.trim() || 'フォルダの名前'}
                aria-label="フォルダの名前"
                onChange={(e) => setFolder((prev) => ({ ...prev, name: e.target.value }))}
              />
              {folderPreview && folder.name.trim() === '' && (
                <span className="muted">キーワードの「{folderPreview}」を名前にします</span>
              )}
            </div>
          )}
        </Field>

        {saveRule.error && <p className="error">{saveRule.error.message}</p>}
        {setRuleFolder.error && (
          <p className="error">
            ルールは保存しましたが、フォルダの指定を保存できませんでした:{' '}
            {setRuleFolder.error.message}
          </p>
        )}
        <div className="form-actions">
          <Link to="/reserves/rules" className="button">
            キャンセル
          </Link>
          <button
            type="submit"
            className="primary"
            disabled={formError !== undefined || saveRule.isPending || setRuleFolder.isPending}
          >
            保存
          </button>
        </div>
        {formError && <p className="muted">{formError}</p>}
      </form>

      <section className="rule-preview">
        <h2>
          一致する番組
          {preview.data && <span className="muted"> {preview.data.length} 件</span>}
          {preview.isFetching && <span className="muted"> 検索中…</span>}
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
    return <p className="muted">条件を入力すると、一致する番組がここに表示されます。</p>;
  }
  if (programs?.length === 0) return <p className="muted">一致する番組はありません。</p>;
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
      番組名
    </Check>
    <Check
      checked={targets.description}
      onChange={(description) => onChange({ ...targets, description }, regExp, caseSensitive)}
    >
      概要
    </Check>
    <Check
      checked={targets.extended}
      onChange={(extended) => onChange({ ...targets, extended }, regExp, caseSensitive)}
    >
      詳細
    </Check>
    <Check checked={regExp} onChange={(value) => onChange(targets, value, caseSensitive)}>
      正規表現
    </Check>
    <Check checked={caseSensitive} onChange={(value) => onChange(targets, regExp, value)}>
      大文字小文字を区別
    </Check>
  </div>
);
