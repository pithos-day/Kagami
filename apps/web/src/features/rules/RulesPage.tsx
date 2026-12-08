import { cn } from 'cn';
import { ChevronDown, ChevronUp, GripVertical } from 'lucide-react';
import { type PointerEvent, useEffect, useMemo, useRef, useState } from 'react';
import { Link, useBlocker } from 'react-router';
import {
  useChannelNames,
  useDeleteRule,
  useRecording,
  useRules,
  useSaveRuleOrder,
  useSetRuleEnabled,
} from '../../api/epgstation/queries.ts';
import { ConfirmDialog } from '../../components/ConfirmDialog.tsx';
import {
  mergeRuleOrder,
  moveItem,
  RECORDING_RULE_REASON,
  type RuleMove,
  ruleMove,
  ruleOrderSaveBlock,
} from '../../lib/ruleOrder.ts';
import { ReservesTabs } from '../reserves/ReservesTabs.tsx';
import { ruleConditionLabels } from './ruleForm.ts';
import { useRowDrag } from './useRowDrag.ts';

export const RulesPage = () => {
  const rules = useRules();
  const setEnabled = useSetRuleEnabled();
  const deleteRule = useDeleteRule();
  const saveOrder = useSaveRuleOrder();
  const recording = useRecording();
  const recordingRuleIds = useMemo(
    () =>
      recording.data &&
      new Set(recording.data.flatMap((r) => (r.ruleId === undefined ? [] : [r.ruleId]))),
    [recording.data],
  );
  // 削除を確かめているルール
  const [deleting, setDeleting] = useState<{ id: number; label: string }>();
  const channelNames = useChannelNames();
  const listRef = useRef<HTMLUListElement>(null);
  // 並べ替えの下書き（ルール ID を並べたい順に）。保存するまで server には送らない
  const [draftIds, setDraftIds] = useState<number[]>();
  // 動かせなかった理由
  const [moveNotice, setMoveNotice] = useState<string>();

  const ruleIds = useMemo(() => rules.data?.rules.map((rule) => rule.id) ?? [], [rules.data]);
  // 一覧を取り直してルールが増えたり消えたりしても、下書きの並びは残す
  const draft = mergeRuleOrder(ruleIds, draftIds);
  const order = draft ?? ruleIds;

  const move = (from: number, to: number) => {
    const m = ruleMove(order, from, to, recordingRuleIds);
    if (m.kind === 'blocked') {
      setMoveNotice(m.reason);
      return;
    }
    setMoveNotice(undefined);
    setDraftIds(moveItem(order, from, to));
  };
  const { drag, start } = useRowDrag(move);

  const discard = () => {
    setDraftIds(undefined);
    setMoveNotice(undefined);
    saveOrder.reset();
  };
  const save = () => {
    if (draft) saveOrder.mutate(draft, { onSuccess: () => setDraftIds(undefined) });
  };
  const saveBlock = draft && ruleOrderSaveBlock(ruleIds, draft, recordingRuleIds);

  // 保存していない並べ替えがあるときは、ページを離れる前に確かめる
  const unsaved = draft !== undefined;
  const blocker = useBlocker(
    ({ currentLocation, nextLocation }) =>
      unsaved && currentLocation.pathname !== nextLocation.pathname,
  );
  useEffect(() => {
    if (!unsaved) return;
    const warn = (e: BeforeUnloadEvent) => e.preventDefault();
    window.addEventListener('beforeunload', warn);
    return () => window.removeEventListener('beforeunload', warn);
  }, [unsaved]);

  if (rules.error) return <p className="page error">{rules.error.message}</p>;
  if (rules.isPending) return <p className="page muted">読み込み中…</p>;

  const error = setEnabled.error ?? deleteRule.error ?? saveOrder.error;
  const byId = new Map(rules.data.rules.map((rule) => [rule.id, rule]));
  const shownIds = drag ? moveItem(order, drag.from, drag.at) : order;
  const shown = shownIds.flatMap((id) => byId.get(id) ?? []);
  const sortable = shown.length > 1 && !saveOrder.isPending;

  return (
    <section className="page">
      <ReservesTabs />
      <div className="page-header">
        <h1>ルール {rules.data.total} 件</h1>
        <Link to="/reserves/rules/new" className="button primary">
          ルールを追加
        </Link>
      </div>
      {rules.data.rules.length > 1 && (
        <p className="muted">
          チューナーが足りないときは、番号の小さい（上の）ルールの予約ほど優先して録画します。
          左端を掴んでドラッグするか、矢印で並べ替えて、「保存」で反映します。
          {rules.data.rules.some((rule) => recordingRuleIds?.has(rule.id)) &&
            ' 「録画中」のルールは、録画が終わるまで動かせません。'}
        </p>
      )}
      {blocker.state === 'blocked' && (
        <ConfirmDialog
          title="並べ替えを保存していません"
          confirmLabel="破棄して移動"
          danger
          onConfirm={() => blocker.proceed()}
          onCancel={() => blocker.reset()}
        >
          <p className="program-dialog-meta">
            このページを離れると、保存していない並べ替えは破棄されます。
          </p>
        </ConfirmDialog>
      )}
      {shown.length > 1 && (
        <div className="rule-order-bar" data-unsaved={unsaved || undefined}>
          <p className="min-w-0 flex-1 text-sm">
            {saveOrder.isPending
              ? '保存しています…'
              : unsaved
                ? (saveBlock ?? '並べ替えを保存していません。')
                : '並べ替えると、ここから保存できます。'}
          </p>
          <button type="button" disabled={!unsaved || saveOrder.isPending} onClick={discard}>
            破棄
          </button>
          <button
            type="button"
            className="primary"
            disabled={!unsaved || saveBlock !== undefined || saveOrder.isPending}
            onClick={save}
          >
            保存
          </button>
        </div>
      )}
      {moveNotice && <p className="error">{moveNotice}</p>}
      {error && <p className="error">{error.message}</p>}
      {deleting && (
        <ConfirmDialog
          title={`「${deleting.label}」のルールを削除しますか？`}
          confirmLabel="削除"
          danger
          onConfirm={() => {
            deleteRule.mutate(deleting.id);
            setDeleting(undefined);
          }}
          onCancel={() => setDeleting(undefined)}
        >
          <p className="program-dialog-meta">このルールで入った予約も削除されます。</p>
        </ConfirmDialog>
      )}
      {rules.data.rules.length === 0 ? (
        <p className="muted">
          ルールはありません。キーワードや放送局を指定すると、一致する番組が自動で予約されます。
        </p>
      ) : (
        <ul className="list" ref={listRef}>
          {shown.map((rule, index) => {
            const s = rule.searchOption;
            const conditions = ruleConditionLabels(s, channelNames);

            return (
              <li
                key={rule.id}
                data-drag-row
                className={cn('list-row flex-wrap', drag?.at === index && 'row-drag-source')}
                data-disabled={!rule.reserveOption.enable || undefined}
              >
                <div className="flex min-w-0 flex-1 basis-64 items-center gap-2">
                  {shown.length > 1 && (
                    <DragHandle
                      reason={recordingRuleIds?.has(rule.id) ? RECORDING_RULE_REASON : undefined}
                      disabled={!sortable}
                      onPointerDown={(e) => listRef.current && start(listRef.current, index, e)}
                    />
                  )}
                  <span
                    className={cn(
                      'min-w-[1.5em] shrink-0 text-center font-semibold tabular-nums',
                      // 保存していない並べ替えで位置が変わったルール
                      ruleIds[index] !== rule.id && 'text-primary underline',
                    )}
                    title={ruleIds[index] !== rule.id ? '優先順位（保存していません）' : '優先順位'}
                    data-drag-position
                  >
                    {index + 1}
                  </span>
                  {shown.length > 1 && (
                    <div className="flex shrink-0 flex-col gap-1">
                      <MoveButton
                        direction="up"
                        move={ruleMove(order, index, index - 1, recordingRuleIds)}
                        disabled={!sortable}
                        onMove={() => move(index, index - 1)}
                      />
                      <MoveButton
                        direction="down"
                        move={ruleMove(order, index, index + 1, recordingRuleIds)}
                        disabled={!sortable}
                        onMove={() => move(index, index + 1)}
                      />
                    </div>
                  )}
                  <div className="min-w-0">
                    <p className="list-title">
                      {s.keyword || '（キーワードなし）'}
                      {rule.isTimeSpecification && <span className="badge">時刻指定</span>}
                      {recordingRuleIds?.has(rule.id) && <span className="badge">録画中</span>}
                    </p>
                    <p className="list-meta">
                      {conditions.join('　')}　予約 {rule.reservesCnt ?? 0} 件
                    </p>
                  </div>
                </div>
                <div className="list-actions ml-auto">
                  <label className="switch">
                    <input
                      type="checkbox"
                      checked={rule.reserveOption.enable}
                      disabled={setEnabled.isPending}
                      onChange={(e) =>
                        setEnabled.mutate({ ruleId: rule.id, enable: e.target.checked })
                      }
                    />
                    有効
                  </label>
                  {!rule.isTimeSpecification && (
                    <Link to={`/reserves/rules/${rule.id}`} className="button">
                      編集
                    </Link>
                  )}
                  <button
                    type="button"
                    className="danger"
                    disabled={deleteRule.isPending}
                    onClick={() =>
                      setDeleting({ id: rule.id, label: s.keyword || 'キーワードなし' })
                    }
                  >
                    削除
                  </button>
                </div>
              </li>
            );
          })}
        </ul>
      )}
    </section>
  );
};

/** 掴んでドラッグする部分。録画中のルールは動かせないので押せなくし、理由を title に出す */
const DragHandle = ({
  reason,
  disabled,
  onPointerDown,
}: {
  reason: string | undefined;
  disabled: boolean;
  onPointerDown: (e: PointerEvent<HTMLElement>) => void;
}) => (
  <button
    type="button"
    className="drag-handle shrink-0 border-0 bg-transparent px-0.5 py-2"
    aria-label="ドラッグして並べ替える"
    title={reason ?? 'ドラッグして並べ替える'}
    disabled={disabled || reason !== undefined}
    onPointerDown={onPointerDown}
  >
    <GripVertical className="size-4" aria-hidden />
  </button>
);

/** ルールを 1 つ上か下へ動かすボタン。動かせないときは押せなくし、理由があれば title にも出す */
const MoveButton = ({
  direction,
  move,
  disabled,
  onMove,
}: {
  direction: 'up' | 'down';
  move: RuleMove;
  disabled: boolean;
  onMove: () => void;
}) => {
  const label = direction === 'up' ? '上へ（優先度を上げる）' : '下へ（優先度を下げる）';
  const Icon = direction === 'up' ? ChevronUp : ChevronDown;
  const reason = move.kind === 'blocked' ? move.reason : undefined;
  return (
    <button
      type="button"
      className="px-1.5 py-0.5"
      aria-label={label}
      title={reason ?? label}
      disabled={move.kind === 'blocked' || disabled}
      onClick={onMove}
    >
      <Icon className="size-4" aria-hidden />
    </button>
  );
};
