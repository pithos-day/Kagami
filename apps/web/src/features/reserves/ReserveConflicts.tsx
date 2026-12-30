import { t } from '../../i18n/index.ts';

/** チューナーが足りなくて予約できない理由。同じ時間に録画する予約の名前を出す */
export const ReserveConflicts = ({ conflicts }: { conflicts: readonly { name: string }[] }) =>
  conflicts.length === 0 ? null : (
    <p className="error">
      {t('program.conflict', {
        names: conflicts.map((r) => t('program.conflict.name', { name: r.name })).join(''),
      })}
    </p>
  );
