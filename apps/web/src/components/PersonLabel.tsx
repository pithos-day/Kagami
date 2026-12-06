import { usePeople } from '../api/kagami/auth.ts';
import { t } from '../i18n/index.ts';
import { UserAvatar } from './UserAvatar.tsx';

type Props = {
  /** ユーザー ID。空文字は削除されたユーザー、undefined は Kagami を通さずに作られたもの */
  userId: string | undefined;
  unknownLabel?: string;
  /** userId が分からなくても、まだ取り直している途中なら「不明」ではなく読み込み中と出す */
  pending?: boolean;
};

/** アイコンと表示名。予約した人や視聴中の人の表示に使う */
export const PersonLabel = ({
  userId,
  unknownLabel = t('person.unknown'),
  pending = false,
}: Props) => {
  const people = usePeople();
  if (userId === undefined) return <span>{pending ? '…' : unknownLabel}</span>;
  const person = people.data?.get(userId);
  return (
    <span className="inline-flex items-center gap-1.5 align-middle leading-none">
      <UserAvatar person={person ?? { id: userId, avatarVersion: 0 }} size={20} />
      <span className="text-trim">
        {person?.displayName ?? (userId === '' || people.data ? t('person.deleted') : '…')}
      </span>
    </span>
  );
};
