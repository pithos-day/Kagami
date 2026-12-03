import { cn } from 'cn';
import { useId } from 'react';
import { avatarUrl, type Person } from '../api/kagami/auth.ts';

/** 初期アイコンの背景色。ユーザー ID から決めるので、リロードしても変わらない */
const PALETTE = [
  '#E0645A',
  '#E07B3C',
  '#C9961A',
  '#4FA05A',
  '#2A9D8F',
  '#3A8FD6',
  '#5865D4',
  '#8A5AD0',
  '#D2558F',
  '#64748B',
];

/** FNV-1a（32bit） */
const hash = (text: string) => {
  let h = 0x811c9dc5;
  for (let i = 0; i < text.length; i++) {
    h ^= text.charCodeAt(i);
    h = Math.imul(h, 0x01000193);
  }
  return h >>> 0;
};

const avatarColor = (userId: string) => PALETTE[hash(userId) % PALETTE.length];

type Props = {
  person: Pick<Person, 'id' | 'avatarVersion'> | undefined;
  /** 表示する大きさ（px） */
  size: number;
  className?: string;
};

/** ユーザーのアイコン。未設定なら、色付きの背景に人型のシルエットを出す */
export const UserAvatar = ({ person, size, className }: Props) => {
  const style = { width: size, height: size };
  const classes = cn('inline-block shrink-0 overflow-hidden rounded-full align-middle', className);
  if (person && person.avatarVersion > 0) {
    return (
      <img src={avatarUrl(person)} alt="" style={style} className={cn(classes, 'object-cover')} />
    );
  }
  return <DefaultAvatar userId={person?.id ?? ''} size={size} className={classes} />;
};

const DefaultAvatar = ({
  userId,
  size,
  className,
}: {
  userId: string;
  size: number;
  className: string;
}) => {
  const shadowId = useId();
  // 小さいと影がにじんで見えるだけなので付けない
  const shadow = size > 40;
  return (
    <svg viewBox="0 0 512 512" width={size} height={size} className={className} aria-hidden="true">
      {shadow && (
        <defs>
          <filter id={shadowId} x="-20%" y="-20%" width="140%" height="140%">
            <feDropShadow dx="0" dy="14" stdDeviation="7" floodColor="#000" floodOpacity="0.22" />
          </filter>
        </defs>
      )}
      <rect width="512" height="512" fill={userId ? avatarColor(userId) : PALETTE[9]} />
      {/* 512 基準で中心 (256, 300) に 0.62 倍。胴は下に伸ばして、下端で切れるようにする */}
      <g
        fill="#FFFFFF"
        filter={shadow ? `url(#${shadowId})` : undefined}
        transform="translate(256 300) scale(0.62) translate(-256 -256)"
      >
        <circle cx="256" cy="128" r="120" />
        <path d="M80 620 V436 C80 344 156 284 256 284 C356 284 432 344 432 436 V620 Z" />
      </g>
    </svg>
  );
};
