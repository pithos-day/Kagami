import {
  useDeleteReserve,
  useUnoverlapReserve,
  useUnskipReserve,
} from '../../api/epgstation/queries.ts';
import { type MessageKey, t } from '../../i18n/index.ts';
import type { ReserveAction } from '../../lib/reserveAction.ts';

/** 予約の取り消し・除外と、その解除。どれかを送っている間は pending、失敗したら error */
export const useReserveActions = () => {
  const remove = useDeleteReserve();
  const unskip = useUnskipReserve();
  const unoverlap = useUnoverlapReserve();
  const run = (action: ReserveAction, reserveId: number) => {
    // 前の操作の失敗を残さない
    for (const m of [remove, unskip, unoverlap]) m.reset();
    ({ cancel: remove, skip: remove, unskip, unoverlap })[action].mutate(reserveId);
  };
  return {
    run,
    pending: remove.isPending || unskip.isPending || unoverlap.isPending,
    error: remove.error ?? unskip.error ?? unoverlap.error,
  };
};

const LABEL = {
  cancel: 'program.cancel',
  skip: 'program.skip',
  unskip: 'program.unskip',
  unoverlap: 'program.unoverlap',
} as const satisfies Record<ReserveAction, MessageKey>;

/** 予約の一覧の行に出す短い文言 */
const SHORT_LABEL = {
  ...LABEL,
  cancel: 'reserves.cancel',
  skip: 'reserves.skip',
} as const satisfies Record<ReserveAction, MessageKey>;

const HINT = {
  cancel: undefined,
  skip: 'reserves.skip.hint',
  unskip: undefined,
  unoverlap: 'reserves.unoverlap.hint',
} as const satisfies Record<ReserveAction, MessageKey | undefined>;

export const ReserveActionButton = ({
  action,
  short = false,
  disabled,
  onClick,
}: {
  action: ReserveAction;
  short?: boolean;
  disabled: boolean;
  onClick: () => void;
}) => {
  const hint = HINT[action];
  return (
    <button
      type="button"
      className={action === 'cancel' || action === 'skip' ? 'danger' : undefined}
      disabled={disabled}
      title={hint && t(hint)}
      onClick={onClick}
    >
      {t((short ? SHORT_LABEL : LABEL)[action])}
    </button>
  );
};
