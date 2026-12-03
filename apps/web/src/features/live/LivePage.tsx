import { useRef, useState } from 'react';
import { NavLink, useParams } from 'react-router';
import { useBroadcasting, useChannels } from '../../api/epgstation/queries.ts';
import { formatRange } from '../../lib/time.ts';
import { AudioSelect } from '../player/AudioSelect.tsx';
import { useQualities } from '../player/backend.ts';
import { CaptionsToggle } from '../player/CaptionsToggle.tsx';
import { FullscreenButton } from '../player/FullscreenButton.tsx';
import { QualitySelect } from '../player/QualitySelect.tsx';
import { SessionPlayer } from '../player/SessionPlayer.tsx';
import type { AudioTrack } from '../player/session.ts';
import { useCaptionsSetting } from '../player/useCaptionsSetting.ts';
import { TunerStatus } from './TunerStatus.tsx';

export const LivePage = () => {
  const params = useParams();
  const channels = useChannels();
  const broadcasting = useBroadcasting();
  const qualities = useQualities();
  const [selected, setSelected] = useState<string>();
  const quality = selected ?? qualities.defaultName;
  const [captions, setCaptions] = useCaptionsSetting();
  const playerRef = useRef<HTMLDivElement>(null);
  const [audio, setAudio] = useState<AudioTrack>('main');

  const channelId =
    params.channelId === undefined ? channels.data?.[0]?.id : Number(params.channelId);
  const channel = channels.data?.find((c) => c.id === channelId);
  const program = broadcasting.data?.find((s) => s.channel.id === channelId)?.programs[0];

  return (
    <section className="page live">
      <nav className="chips">
        {channels.data?.map((c) => (
          <NavLink key={c.id} to={`/live/${c.id}`} className="chip">
            {c.name}
          </NavLink>
        ))}
      </nav>

      {channelId !== undefined && quality !== undefined && (
        <SessionPlayer
          key={channelId}
          source={{ kind: 'live', channelId, audio }}
          sourceKey={`live:${channelId}:${audio}`}
          quality={quality}
          captions={captions}
          ref={playerRef}
        />
      )}

      <div className="live-info">
        <div>
          <p className="list-meta">
            {channel?.name}
            {program && `　${formatRange(program.startAt, program.endAt)}`}
          </p>
          <h1>{program?.name ?? ''}</h1>
        </div>
        <div className="inline-fields">
          <CaptionsToggle checked={captions} onChange={setCaptions} />
          <AudioSelect value={audio} onChange={setAudio} />
          <FullscreenButton target={playerRef} />
          {quality !== undefined && (
            <QualitySelect names={qualities.names} value={quality} onChange={setSelected} />
          )}
        </div>
      </div>
      <TunerStatus />
      {program?.description && <p>{program.description}</p>}
    </section>
  );
};
