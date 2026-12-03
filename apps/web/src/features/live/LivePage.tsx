import { useState } from 'react';
import { NavLink, useParams } from 'react-router';
import { useBroadcasting, useChannels, useHlsModes } from '../../api/epgstation/queries.ts';
import { formatRange } from '../../lib/time.ts';
import { ModeSelect } from '../player/ModeSelect.tsx';
import { SessionPlayer } from '../player/SessionPlayer.tsx';

export const LivePage = () => {
  const params = useParams();
  const channels = useChannels();
  const broadcasting = useBroadcasting();
  const modes = useHlsModes('live');
  const [mode, setMode] = useState(0);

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

      {channelId !== undefined && modes.length > 0 && (
        <SessionPlayer
          key={channelId}
          source={{ kind: 'live', channelId }}
          sourceKey={`live:${channelId}`}
          mode={mode}
        />
      )}
      {channels.data && modes.length === 0 && (
        <p className="error">EPGStation の設定でライブの HLS が有効になっていません。</p>
      )}

      <div className="live-info">
        <div>
          <p className="list-meta">
            {channel?.name}
            {program && `　${formatRange(program.startAt, program.endAt)}`}
          </p>
          <h1>{program?.name ?? ''}</h1>
        </div>
        {modes.length > 0 && <ModeSelect modes={modes} value={mode} onChange={setMode} />}
      </div>
      {program?.description && <p>{program.description}</p>}
    </section>
  );
};
