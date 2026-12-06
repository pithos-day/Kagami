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
      {/* 省略記号のための切り取りは横だけにする（text-trim で字が箱からはみ出すので） */}
      <span className="min-w-0 overflow-x-clip text-ellipsis whitespace-nowrap text-trim">
        {channel?.name ?? channelId}
      </span>
    </span>
  );
};
