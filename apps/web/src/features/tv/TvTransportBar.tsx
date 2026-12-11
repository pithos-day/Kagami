import { Pause, Play, RotateCcw, RotateCw } from 'lucide-react';
import { useEffect, useState } from 'react';
import type { Tv, TvControl } from '../../api/kagami/tvs.ts';
import { Button } from '../../components/ui/button.tsx';
import { Slider } from '../../components/ui/slider.tsx';
import { t } from '../../i18n/index.ts';
import {
  clampSeek,
  currentTransport,
  estimateWall,
  seekSettled,
  transportLabel,
  transportRatio,
} from '../../lib/tvTransport.ts';
import { useNow } from '../../lib/useNow.ts';
import type { PlaybackHandle } from '../player/playbackHandle.tsx';

/** 10 秒戻る・進むで動く秒数 */
const SKIP_SEC = 10;

/**
 * リモコンから TV の再生位置を読んだり動かしたりするもの（プレイヤーの PlaybackHandle と同じ形）。
 * TV の報告から見積もり、動かすときは TV にシークを送る。まだ報告がなければ undefined
 */
export const useTvPlayback = (
  tv: Tv,
  receivedAt: number,
  send: (c: TvControl) => void,
): { handle: PlaybackHandle; seek: (wall: number) => number } | undefined => {
  const transport = currentTransport(tv);
  if (!transport) return undefined;
  const playing = tv.playback?.status === 'playing';
  const seek = (wall: number) => {
    const target = clampSeek(wall, transport);
    send({ transport: { action: 'seek', wall: target } });
    return target;
  };
  return {
    handle: {
      wallTime: () => estimateWall(transport, receivedAt, Date.now(), playing),
      seek: (wall) => void seek(wall),
      ranges: () => (transport.ranges ?? []).map(([from, to]) => ({ from, to })),
    },
    seek,
  };
};

/**
 * TV の再生バーと、一時停止・再生、10 秒戻る・進む、ライブに戻る。ライブ（タイムシフト）も録画も放送時刻で動かす。
 * receivedAt は TV の状態を受け取った時刻（あいだの再生位置を見積もる）
 */
export const TvTransportBar = ({
  tv,
  receivedAt,
  disabled,
  send,
}: {
  tv: Tv;
  receivedAt: number;
  disabled: boolean;
  send: (c: TvControl) => void;
}) => {
  const now = useNow(1000);
  const transport = currentTransport(tv);
  const playback = useTvPlayback(tv, receivedAt, send);
  // つまみを動かしているあいだは手元の値を、送ったあとは TV が動いたと報告するまで行き先を出す
  const [dragging, setDragging] = useState<number>();
  const [pending, setPending] = useState<{ wall: number; at: number }>();
  useEffect(() => {
    if (pending && seekSettled(pending, transport, receivedAt, now)) setPending(undefined);
  }, [pending, transport, receivedAt, now]);

  const live = !tv.recorded;
  if (!transport || !playback) {
    return (
      <p className="m-0 text-sm text-muted-foreground" role="status">
        {t('tv.transport.waiting')}
      </p>
    );
  }
  const estimated = estimateWall(transport, receivedAt, now, tv.playback?.status === 'playing');
  const wall = dragging ?? pending?.wall ?? estimated;
  const seekTo = (target: number) => setPending({ wall: playback.seek(target), at: Date.now() });
  const atLive = live && transport.atLive && !transport.paused && pending === undefined;

  return (
    <div className="flex flex-col gap-2">
      {/* 再生できる区間（ライブでは TV が受信した区間）を、つまみの下に色で出す */}
      <div className="relative h-1.5 overflow-hidden rounded-full bg-muted" aria-hidden>
        {transport.ranges?.map(([from, to]) => (
          <div
            key={from}
            className="absolute inset-y-0 bg-primary/40"
            style={{
              left: `${transportRatio(transport, from) * 100}%`,
              width: `${(transportRatio(transport, to) - transportRatio(transport, from)) * 100}%`,
            }}
          />
        ))}
      </div>
      <Slider
        aria-label={t('tv.transport.seek')}
        min={transport.from}
        max={transport.to}
        step={1000}
        disabled={disabled}
        value={[wall]}
        onValueChange={([v]) => setDragging(v)}
        onValueCommit={([v]) => {
          setDragging(undefined);
          if (v !== undefined) seekTo(v);
        }}
      />
      <div className="flex flex-wrap items-center gap-2">
        <Button
          variant="ghost"
          size="icon-lg"
          disabled={disabled}
          aria-label={t('player.rewind')}
          title={t('player.rewind')}
          onClick={() => seekTo(wall - SKIP_SEC * 1000)}
        >
          <RotateCcw aria-hidden />
        </Button>
        <Button
          variant="outline"
          size="icon-lg"
          disabled={disabled}
          aria-label={transport.paused ? t('player.play') : t('player.pause')}
          onClick={() => send({ transport: { action: transport.paused ? 'play' : 'pause' } })}
        >
          {transport.paused ? <Play aria-hidden /> : <Pause aria-hidden />}
        </Button>
        <Button
          variant="ghost"
          size="icon-lg"
          disabled={disabled || atLive}
          aria-label={t('player.forward')}
          title={atLive ? t('player.forward.atLive') : t('player.forward')}
          onClick={() => seekTo(wall + SKIP_SEC * 1000)}
        >
          <RotateCw aria-hidden />
        </Button>
        <span className="text-sm tabular-nums">{transportLabel(transport, wall, live)}</span>
        {live && (
          <Button
            className="ml-auto"
            variant={atLive ? 'ghost' : 'outline'}
            size="sm"
            disabled={disabled || atLive}
            onClick={() => {
              setPending(undefined);
              send({ transport: { action: 'live' } });
            }}
          >
            <span
              aria-hidden
              className={
                atLive
                  ? 'size-2 rounded-full bg-red-600'
                  : 'size-2 rounded-full bg-muted-foreground'
              }
            />
            {atLive ? t('player.live') : t('player.backToLive')}
          </Button>
        )}
      </div>
    </div>
  );
};
