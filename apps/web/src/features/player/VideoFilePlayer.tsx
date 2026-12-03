import { useRef, useState } from 'react';
import type { Media } from './HlsVideo.tsx';
import { PlayerControls } from './PlayerControls.tsx';

/** エンコード済みの動画ファイルを、自前の操作部で再生する */
export const VideoFilePlayer = ({ src }: { src: string }) => {
  const playerRef = useRef<HTMLDivElement>(null);
  const [media, setMedia] = useState<Media>();
  return (
    <div className="player" ref={playerRef}>
      <video
        ref={(video) => {
          setMedia(video ? { video, hls: undefined } : undefined);
        }}
        className="player-video"
        src={src}
        playsInline
        autoPlay
      >
        <track kind="captions" />
      </video>
      {media && (
        <PlayerControls media={media} timeline={{ kind: 'file' }} fullscreenTarget={playerRef} />
      )}
    </div>
  );
};
