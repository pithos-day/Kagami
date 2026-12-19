import { cn } from 'cn';
import { usePeople } from '../api/kagami/auth.ts';
import { t } from '../i18n/index.ts';
import { UserAvatar } from './UserAvatar.tsx';

type Props = {
  /** ユーザー ID。空文字は削除されたユーザー、undefined は Kagami を通さずに作られたもの */
  userId: string | undefined;
  unknownLabel?: string;
  /** userId が分からなくても、まだ取り直している途中なら「不明」ではなく読み込み中と出す */
  pending?: boolean;
  /** 幅が足りないとき、表示名を「…」で縮める（横に並べた行を折り返させない） */
  truncate?: boolean;
};

/** アイコンと表示名。予約した人や視聴中の人の表示に使う */
export const PersonLabel = ({
  userId,
  unknownLabel = t('person.unknown'),
  pending = false,
  truncate = false,
}: Props) => {
  const people = usePeople();
  if (userId === undefined) return <span>{pending ? '…' : unknownLabel}</span>;
  const person = people.data?.get(userId);
  return (
    <span
      className={cn(
        'inline-flex items-center gap-1.5 align-middle leading-none',
        truncate && 'max-w-full min-w-0',
      )}
    >
      <UserAvatar person={person ?? { id: userId, avatarVersion: 0 }} size={20} />
      <span className={cn('text-trim', truncate && 'min-w-0 truncate')}>
        {person?.displayName ?? (userId === '' || people.data ? t('person.deleted') : '…')}
      </span>
    </span>
  );
};
