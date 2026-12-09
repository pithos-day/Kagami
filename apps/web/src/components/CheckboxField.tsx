/** 見出しと説明が付いたチェックボックス。押せないときは薄くして、説明に理由を出す */
export const CheckboxField = ({
  label,
  description,
  checked,
  disabled = false,
  onChange,
}: {
  label: string;
  description: string;
  checked: boolean;
  disabled?: boolean;
  onChange: (value: boolean) => void;
}) => (
  <label
    className={`flex items-start gap-3 rounded-lg border p-3 ${disabled ? 'cursor-not-allowed opacity-60' : 'cursor-pointer'}`}
  >
    <input
      type="checkbox"
      className="mt-0.5 size-4 accent-primary"
      checked={checked}
      disabled={disabled}
      onChange={(e) => onChange(e.target.checked)}
    />
    <span>
      <span className="block text-sm font-medium">{label}</span>
      <span className="block text-sm text-muted-foreground">{description}</span>
    </span>
  </label>
);
