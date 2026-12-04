import { useMemo, useRef, useState } from 'react';
import { useParams } from 'react-router';
import { useBroadcasting, useChannels } from '../../api/epgstation/queries.ts';
import { headerSwipeHandlers } from '../../lib/headerReveal.ts';
import { formatRange } from '../../lib/time.ts';
import { ChannelLogo } from '../channels/ChannelLogo.tsx';
import { OnAirList } from '../channels/OnAirList.tsx';
import { LiveComments } from '../jikkyo/LiveComments.tsx';
import { useCommentsSetting } from '../jikkyo/useCommentsSetting.ts';
import { useJikkyo } from '../jikkyo/useJikkyo.ts';
import { useQualities } from '../player/backend.ts';
import { PlayerControls } from '../player/PlayerControls.tsx';
import { SessionPlayer } from '../player/SessionPlayer.tsx';
import { SignalBars } from '../player/SignalBars.tsx';
import type { AudioTrack, Signal } from '../player/session.ts';
import { useCaptionsSetting } from '../player/useCaptionsSetting.ts';
import { TunerStatus } from './TunerStatus.tsx';

/** ライブ視聴。右側（狭い画面では下）に、いま放送中のほかのチャンネルを並べる */
export const LivePage = () => {
  const params = useParams();
  const channels = useChannels();
  const broadcasting = useBroadcasting();
  const qualities = useQualities();
  const [selected, setSelected] = useState<string>();
  const quality = selected ?? qualities.defaultName;
  const [captions, setCaptions] = useCaptionsSetting();
  const [comments, setComments] = useCommentsSetting();
  const playerRef = useRef<HTMLDivElement>(null);
  const [audio, setAudio] = useState<AudioTrack>('main');
  const [signal, setSignal] = useState<{ key: string; value: Signal }>();

  const channelId =
    params.channelId === undefined ? channels.data?.[0]?.id : Number(params.channelId);
  const channel = channels.data?.find((c) => c.id === channelId);
  const schedule = broadcasting.data?.find((s) => s.channel.id === channelId);
  const program = schedule?.programs[0];
  const jikkyo = useJikkyo(
    program && schedule
      ? {
          name: program.name,
          startAt: program.startAt,
          endAt: program.endAt,
          channelType: schedule.channel.channelType,
        }
      : undefined,
  );
  const jikkyoId = jikkyo.available ? jikkyo.channel.id : undefined;
  const sourceKey = `live:${channelId}:${audio}`;
  const swipe = useMemo(headerSwipeHandlers, []);

  return (
    // スマホではプレイヤーを余白なしで画面の上に固定し、下の番組情報や放送中の一覧だけスクロールする
    <section className="mx-auto grid max-w-[96rem] gap-6 p-4 max-sm:gap-4 max-sm:p-0 max-sm:pb-4 lg:grid-cols-[minmax(0,1fr)_24rem]">
      {/* スマホでは列の囲みをなくし、プレイヤーがページの最後まで上に固定されるようにする */}
      <div className="flex min-w-0 flex-col gap-4 max-sm:contents">
        <div
          className="live-player max-sm:sticky max-sm:top-0 max-sm:z-20"
          // プレイヤーを掴んで下にスワイプしたらヘッダーを出す
          {...swipe}
        >
          {channelId !== undefined && quality !== undefined && (
            <SessionPlayer
              key={channelId}
              source={{ kind: 'live', channelId, audio }}
              sourceKey={sourceKey}
              quality={quality}
              captions={captions}
              onSignal={(value) => setSignal({ key: sourceKey, value })}
              ref={playerRef}
              renderControls={(media) => (
                <>
                  {comments && jikkyoId && (
                    <LiveComments key={jikkyoId} media={media} jikkyoId={jikkyoId} />
                  )}
                  <PlayerControls
                    media={media}
                    timeline={{
                      kind: 'live',
                      programStart: program?.startAt,
                      programEnd: program?.endAt,
                    }}
                    fullscreenTarget={playerRef}
                    captions={{ value: captions, onChange: setCaptions }}
                    comments={{
                      value: comments,
                      onChange: setComments,
                      label: jikkyo.available ? jikkyo.label : undefined,
                      disabledReason: jikkyo.available ? undefined : jikkyo.reason,
                    }}
                    audio={{ value: audio, onChange: setAudio }}
                    quality={{ names: qualities.names, value: quality, onChange: setSelected }}
                  />
                </>
              )}
            />
          )}
        </div>

        {/* 受信状況は番組名の長さで位置が変わらないよう、右端に固定する */}
        <div className="flex items-start gap-3 max-sm:px-4">
          {channel && (
            <ChannelLogo channelId={channel.id} name={channel.name} hasLogo={channel.hasLogoData} />
          )}
          <div className="min-w-0 flex-1">
            <p className="text-sm text-muted-foreground">
              {channel?.name}
              {program && `　${formatRange(program.startAt, program.endAt)}`}
            </p>
            <h1 className="text-xl font-bold">{program?.name ?? ''}</h1>
          </div>
          <div className="shrink-0 pt-1">
            <SignalBars signal={signal?.key === sourceKey ? signal.value : undefined} />
          </div>
        </div>
        <div className="max-sm:px-4">
          <TunerStatus />
        </div>
        {program?.description && (
          <p className="whitespace-pre-wrap max-sm:px-4">{program.description}</p>
        )}
      </div>

      <aside className="min-w-0 max-sm:px-4">
        <h2 className="mb-2 text-base font-bold">放送中</h2>
        <OnAirList currentChannelId={channelId} />
      </aside>
    </section>
  );
};
