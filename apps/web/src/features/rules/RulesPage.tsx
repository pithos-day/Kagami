import { ChevronDown, ChevronUp } from 'lucide-react';
import { useMemo, useState } from 'react';
import { Link } from 'react-router';
import {
  useChannelNames,
  useDeleteRule,
  useRecording,
  useRules,
  useSetRuleEnabled,
  useSwapRules,
} from '../../api/epgstation/queries.ts';
import { ConfirmDialog } from '../../components/ConfirmDialog.tsx';
import { RECORDING_RULE_REASON, type RuleMove, ruleMove } from '../../lib/ruleOrder.ts';
import { ReservesTabs } from '../reserves/ReservesTabs.tsx';
import { ruleConditionLabels } from './ruleForm.ts';

export const RulesPage = () => {
  const rules = useRules();
  const setEnabled = useSetRuleEnabled();
  const deleteRule = useDeleteRule();
  const swapRules = useSwapRules();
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

  if (rules.error) return <p className="page error">{rules.error.message}</p>;
  if (rules.isPending) return <p className="page muted">読み込み中…</p>;

  const error = setEnabled.error ?? deleteRule.error ?? swapRules.error;
  const ruleIds = rules.data.rules.map((rule) => rule.id);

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
          チューナーが足りないときは、上のルールの予約ほど優先して録画します。矢印で並べ替えられます。
          {rules.data.rules.some((rule) => recordingRuleIds?.has(rule.id)) &&
            ` ${RECORDING_RULE_REASON}`}
        </p>
      )}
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
        <ul className="list">
          {rules.data.rules.map((rule, index) => {
            const s = rule.searchOption;
            const conditions = ruleConditionLabels(s, channelNames);

            return (
              <li
                key={rule.id}
                className="list-row"
                data-disabled={!rule.reserveOption.enable || undefined}
              >
                <div className="flex min-w-0 items-center gap-3">
                  {ruleIds.length > 1 && (
                    <div className="flex shrink-0 flex-col gap-1">
                      <MoveButton
                        direction="up"
                        move={ruleMove(ruleIds, index, -1, recordingRuleIds)}
                        pending={swapRules.isPending}
                        onSwap={(a, b) => swapRules.mutate({ a, b })}
                      />
                      <MoveButton
                        direction="down"
                        move={ruleMove(ruleIds, index, 1, recordingRuleIds)}
                        pending={swapRules.isPending}
                        onSwap={(a, b) => swapRules.mutate({ a, b })}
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
                <div className="list-actions">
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

/** ルールを 1 つ上か下へ動かすボタン。動かせないときは押せなくし、理由があれば title にも出す */
const MoveButton = ({
  direction,
  move,
  pending,
  onSwap,
}: {
  direction: 'up' | 'down';
  move: RuleMove;
  pending: boolean;
  onSwap: (a: number, b: number) => void;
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
      disabled={move.kind === 'blocked' || pending}
      onClick={() => move.kind === 'swap' && onSwap(move.a, move.b)}
    >
      <Icon className="size-4" aria-hidden />
    </button>
  );
};
