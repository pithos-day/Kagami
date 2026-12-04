import { type ComponentProps, type ReactNode, useRef, useState } from 'react';
import type { Media } from './HlsVideo.tsx';
import { PlayerControls } from './PlayerControls.tsx';

type Props = {
  src: string;
  /** 映像と操作部の間に重ねるもの（実況コメントなど） */
  overlay?: (media: Media) => ReactNode;
  comments?: ComponentProps<typeof PlayerControls>['comments'];
};

/** エンコード済みの動画ファイルを、自前の操作部で再生する */
export const VideoFilePlayer = ({ src, overlay, comments }: Props) => {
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
      {media && overlay?.(media)}
      {media && (
        <PlayerControls
          media={media}
          timeline={{ kind: 'file' }}
          fullscreenTarget={playerRef}
          comments={comments}
        />
      )}
    </div>
  );
};
