type Props = { names: string[]; value: string; onChange: (quality: string) => void };

export const QualitySelect = ({ names, value, onChange }: Props) => (
  <label className="inline-fields">
    画質
    <select value={value} onChange={(e) => onChange(e.target.value)}>
      {names.map((name) => (
        <option key={name} value={name}>
          {name}
        </option>
      ))}
    </select>
  </label>
);
