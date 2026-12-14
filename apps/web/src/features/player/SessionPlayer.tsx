import { type ReactNode, type Ref, useEffect, useState } from 'react';
import { t } from '../../i18n/index.ts';
import { HlsVideo, type Media } from './HlsVideo.tsx';
import { PlayerFrame } from './pip.tsx';
import type { PlaybackSource, Signal } from './session.ts';
import { usePlaybackSession } from './usePlaybackSession.ts';

type Props = {
  source: PlaybackSource;
  sourceKey: string;
  quality: string;
  /** ARIB 字幕を表示するか */
  captions?: boolean;
  /** 再生位置（録画の先頭からの秒） */
  onTimeUpdate?: (position: number) => void;
  /** ライブの受信状況が届いたとき */
  onSignal?: (signal: Signal) => void;
  /** 音を消して再生する */
  muted?: boolean;
  /** キャストのボタンを映像に重ねない */
  disableRemotePlayback?: boolean;
  /** 再生中に重ねる操作部。datacastUrl はライブのデータ放送のパケットを流す URL */
  renderControls?: (media: Media, startPosition: number, datacastUrl?: string) => ReactNode;
  /** 開始に失敗したか、再生中に止まったとき */
  onError?: (error: Error) => void;
  /** 再生が進まなくなったとき（true）と、また進み始めたとき（false） */
  onStallChange?: (stalled: boolean) => void;
  /** プレイヤーの枠。全画面にするときに使う */
  ref?: Ref<HTMLDivElement>;
  /** ライブをプレイリストの末尾から何本ぶん遅らせて再生するか（HlsVideo の liveSyncDurationCount） */
  liveSyncDurationCount?: number;
};

/** セッションを開始して、準備ができたら HLS を再生する */
export const SessionPlayer = ({
  source,
  sourceKey,
  quality,
  captions,
  onTimeUpdate,
  onSignal,
  muted,
  disableRemotePlayback,
  renderControls,
  onError,
  onStallChange,
  ref,
  liveSyncDurationCount,
}: Props) => {
  const session = usePlaybackSession(source, sourceKey, quality, onSignal);
  const error = session.status === 'error' ? session.error : undefined;
  const [media, setMedia] = useState<Media>();
  // biome-ignore lint/correctness/useExhaustiveDependencies: エラーが変わったときだけ知らせる
  useEffect(() => {
    if (error) onError?.(error);
  }, [error]);

  return (
    <PlayerFrame ref={ref}>
      {session.status === 'ready' ? (
        <HlsVideo
          src={session.playlistUrl}
          fromStart={source.kind === 'recorded'}
          captions={captions}
          muted={muted}
          disableRemotePlayback={disableRemotePlayback}
          onMedia={setMedia}
          onStallChange={onStallChange}
          liveSyncDurationCount={source.kind === 'live' ? liveSyncDurationCount : undefined}
          onTimeUpdate={(currentTime) => onTimeUpdate?.(session.startPosition + currentTime)}
        />
      ) : (
        <div className="player-placeholder">
          {session.status === 'error' ? (
            <p className="error">{session.error.message}</p>
          ) : (
            <p>{t('player.transcode.preparing')}</p>
          )}
        </div>
      )}
      {session.status === 'ready' &&
        media &&
        renderControls?.(media, session.startPosition, session.datacastUrl)}
    </PlayerFrame>
  );
};
