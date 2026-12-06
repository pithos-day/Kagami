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
          className="h-4 w-7 rounded-sm text-[0.5rem]"
        />
      )}
      <span className="truncate">{channel?.name ?? channelId}</span>
    </span>
  );
};
