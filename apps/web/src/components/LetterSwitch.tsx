import { cn } from 'cn';

// 録画一覧・クリップ・ゴミ箱の切り替え（RecordedTabs）と同じ見た目にする（button の枠と背景は消す）
const tab =
  'min-w-8 rounded-md border-0 px-2 py-1 text-sm font-medium transition-colors hover:text-foreground';
const active = 'bg-background text-foreground shadow-sm';
const inactive = 'bg-transparent text-muted-foreground';

/** 何番目かの文字（A, B, C...） */
export const letterOf = (index: number) => String.fromCharCode(65 + index);

/**
 * 試験的な機能で、やり方を A, B, C... で切り替えるボタン。
 * それぞれの説明（describe）は、ボタンに合わせたときに出す。note はボタンの右に添える状態（解析中など）
 */
export const LetterSwitch = <T extends string>({
  label,
  options,
  value,
  onChange,
  describe,
  note,
  className,
}: {
  label: string;
  options: readonly T[];
  value: T;
  onChange: (value: T) => void;
  describe: (option: T) => string;
  note?: string;
  className?: string;
}) => (
  <div className={cn('inline-flex min-w-0 items-center gap-2', className)}>
    <fieldset
      aria-label={label}
      title={label}
      className="m-0 inline-flex min-w-0 gap-1 rounded-lg border-0 bg-muted p-1"
    >
      {options.map((option, i) => {
        const text = `${letterOf(i)}: ${describe(option)}`;
        return (
          <button
            key={option}
            type="button"
            aria-pressed={option === value}
            aria-label={text}
            title={text}
            className={`${tab} ${option === value ? active : inactive}`}
            onClick={() => onChange(option)}
          >
            {letterOf(i)}
          </button>
        );
      })}
    </fieldset>
    {note && <span className="text-xs text-muted-foreground">{note}</span>}
  </div>
);
