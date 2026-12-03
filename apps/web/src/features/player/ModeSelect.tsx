type Props = { modes: string[]; value: number; onChange: (mode: number) => void };

export const ModeSelect = ({ modes, value, onChange }: Props) => (
  <label className="inline-fields">
    画質
    <select value={value} onChange={(e) => onChange(Number(e.target.value))}>
      {modes.map((name, mode) => (
        // 添字が API の mode なので key にも使う
        // biome-ignore lint/suspicious/noArrayIndexKey: 並び順は設定ファイルで固定
        <option key={mode} value={mode}>
          {name}
        </option>
      ))}
    </select>
  </label>
);
