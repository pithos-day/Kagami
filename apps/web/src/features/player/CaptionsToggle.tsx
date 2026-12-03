type Props = { checked: boolean; onChange: (checked: boolean) => void };

export const CaptionsToggle = ({ checked, onChange }: Props) => (
  <label className="inline-fields">
    <input type="checkbox" checked={checked} onChange={(e) => onChange(e.target.checked)} />
    字幕
  </label>
);
