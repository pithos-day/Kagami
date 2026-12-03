import type { AudioTrack } from './session.ts';

type Props = { value: AudioTrack; onChange: (audio: AudioTrack) => void };

export const AudioSelect = ({ value, onChange }: Props) => (
  <label className="inline-fields">
    音声
    <select value={value} onChange={(e) => onChange(e.target.value as AudioTrack)}>
      <option value="main">主音声</option>
      <option value="sub">副音声</option>
    </select>
  </label>
);
