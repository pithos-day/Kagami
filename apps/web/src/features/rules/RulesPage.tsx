import { useMemo, useState } from 'react';
import { Link } from 'react-router';
import {
  useChannels,
  useDeleteRule,
  useRules,
  useSetRuleEnabled,
} from '../../api/epgstation/queries.ts';
import { ConfirmDialog } from '../../components/ConfirmDialog.tsx';
import { ReservesTabs } from '../reserves/ReservesTabs.tsx';
import { ruleConditionLabels } from './ruleForm.ts';

export const RulesPage = () => {
  const rules = useRules();
  const channels = useChannels();
  const setEnabled = useSetRuleEnabled();
  const deleteRule = useDeleteRule();
  // 削除を確かめているルール
  const [deleting, setDeleting] = useState<{ id: number; label: string }>();
  const channelNames = useMemo(
    () => new Map(channels.data?.map((channel) => [channel.id, channel.name])),
    [channels.data],
  );

  if (rules.error) return <p className="page error">{rules.error.message}</p>;
  if (rules.isPending) return <p className="page muted">読み込み中…</p>;

  const error = setEnabled.error ?? deleteRule.error;

  return (
    <section className="page">
      <ReservesTabs />
      <div className="page-header">
        <h1>ルール {rules.data.total} 件</h1>
        <Link to="/reserves/rules/new" className="button primary">
          ルールを追加
        </Link>
      </div>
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
          {rules.data.rules.map((rule) => {
            const s = rule.searchOption;
            const conditions = ruleConditionLabels(s, channelNames);

            return (
              <li
                key={rule.id}
                className="list-row"
                data-disabled={!rule.reserveOption.enable || undefined}
              >
                <div>
                  <p className="list-title">
                    {s.keyword || '（キーワードなし）'}
                    {rule.isTimeSpecification && <span className="badge">時刻指定</span>}
                  </p>
                  <p className="list-meta">
                    {conditions.join('　')}　予約 {rule.reservesCnt ?? 0} 件
                  </p>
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
