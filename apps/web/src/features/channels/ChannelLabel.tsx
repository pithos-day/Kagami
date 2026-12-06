import { cn } from 'cn';
import { useChannels } from '../../api/epgstation/queries.ts';
import { ChannelLogo } from './ChannelLogo.tsx';

/** 小さいロゴを付けたチャンネル名。チャンネル一覧がまだ取れていなければ ID だけを出す */
export const ChannelLabel = ({
  channelId,
  className,
}: {
  channelId: number;
  className?: string;
}) => {
  const channels = useChannels();
  const channel = channels.data?.find((c) => c.id === channelId);
  return (
    <span className={cn('flex min-w-0 items-center gap-1.5', className)}>
      {channel && (
        <ChannelLogo
          channelId={channel.id}
          name={channel.name}
          hasLogo={channel.hasLogoData}
          className="h-4 rounded-sm text-[0.5rem]"
        />
      )}
      {/*
        文字の箱は行の高さぶん上下に余白があり、日本語の字はその中心からずれて描かれるので、
        余白を削って（text-box）字の見た目の高さでロゴと中央をそろえる。削ると字が箱からはみ出すので、
        省略記号のための切り取りは横だけにする（overflow-x: clip）
      */}
      <span className="min-w-0 overflow-x-clip text-ellipsis whitespace-nowrap [text-box:trim-both_cap_alphabetic]">
        {channel?.name ?? channelId}
      </span>
    </span>
  );
};
