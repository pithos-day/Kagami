import { usePeople } from '../api/kagami/auth.ts';
import { UserAvatar } from './UserAvatar.tsx';

type Props = {
  /** ユーザー ID。空文字は削除されたユーザー、undefined は Kagami を通さずに作られたもの */
  userId: string | undefined;
  unknownLabel?: string;
};

/** アイコンと表示名。予約した人や視聴中の人の表示に使う */
export const PersonLabel = ({ userId, unknownLabel = '不明' }: Props) => {
  const people = usePeople();
  if (userId === undefined) return <span>{unknownLabel}</span>;
  const person = people.data?.get(userId);
  return (
    <span className="inline-flex items-center gap-1.5 align-middle leading-none">
      <UserAvatar person={person ?? { id: userId, avatarVersion: 0 }} size={20} />
      <span>
        {person?.displayName ?? (userId === '' || people.data ? '削除されたユーザー' : '…')}
      </span>
    </span>
  );
};
