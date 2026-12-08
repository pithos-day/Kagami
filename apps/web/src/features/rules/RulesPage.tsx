import { cn } from 'cn';
import { ChevronDown, ChevronUp, GripVertical } from 'lucide-react';
import { type PointerEvent, useMemo, useRef, useState } from 'react';
import { Link } from 'react-router';
import {
  useChannelNames,
  useDeleteRule,
  useMoveRules,
  useRecording,
  useRules,
  useSetRuleEnabled,
} from '../../api/epgstation/queries.ts';
import { ConfirmDialog } from '../../components/ConfirmDialog.tsx';
import { moveItem, RECORDING_RULE_REASON, type RuleMove, ruleMove } from '../../lib/ruleOrder.ts';
import { ReservesTabs } from '../reserves/ReservesTabs.tsx';
import { ruleConditionLabels } from './ruleForm.ts';
import { useRowDrag } from './useRowDrag.ts';

export const RulesPage = () => {
  const rules = useRules();
  const setEnabled = useSetRuleEnabled();
  const deleteRule = useDeleteRule();
  const moveRules = useMoveRules();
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
  // 並べ替えを送ってから一覧を取り直すまでは、動かしたあとの並びで出す
  const [moving, setMoving] = useState<{ from: number; to: number }>();
  // ドロップしたが動かせなかった理由
  const [moveNotice, setMoveNotice] = useState<string>();

  const move = (from: number, to: number) => {
    const ids = rules.data?.rules.map((rule) => rule.id) ?? [];
    const m = ruleMove(ids, from, to, recordingRuleIds);
    if (m.kind === 'blocked') {
      setMoveNotice(m.reason);
      return;
    }
    setMoveNotice(undefined);
    setMoving({ from, to });
    moveRules.mutate(m.ids, { onSettled: () => setMoving(undefined) });
  };
  const { drag, start } = useRowDrag(move);

  if (rules.error) return <p className="page error">{rules.error.message}</p>;
  if (rules.isPending) return <p className="page muted">読み込み中…</p>;

  const error = setEnabled.error ?? deleteRule.error ?? moveRules.error;
  const order = drag ? { from: drag.from, to: drag.at } : moving;
  const shown = order ? moveItem(rules.data.rules, order.from, order.to) : rules.data.rules;
  const ruleIds = shown.map((rule) => rule.id);
  const sortable = ruleIds.length > 1 && !moveRules.isPending;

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
          左端を掴んでドラッグするか、矢印で並べ替えられます。
          {rules.data.rules.some((rule) => recordingRuleIds?.has(rule.id)) &&
            ' 「録画中」のルールは、録画が終わるまで動かせません。'}
        </p>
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
                  {ruleIds.length > 1 && (
                    <DragHandle
                      reason={recordingRuleIds?.has(rule.id) ? RECORDING_RULE_REASON : undefined}
                      disabled={!sortable}
                      onPointerDown={(e) => listRef.current && start(listRef.current, index, e)}
                    />
                  )}
                  <span
                    className="min-w-[1.5em] shrink-0 text-center font-semibold tabular-nums"
                    title="優先順位"
                    data-drag-position
                  >
                    {index + 1}
                  </span>
                  {ruleIds.length > 1 && (
                    <div className="flex shrink-0 flex-col gap-1">
                      <MoveButton
                        direction="up"
                        move={ruleMove(ruleIds, index, index - 1, recordingRuleIds)}
                        disabled={!sortable}
                        onMove={() => move(index, index - 1)}
                      />
                      <MoveButton
                        direction="down"
                        move={ruleMove(ruleIds, index, index + 1, recordingRuleIds)}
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
