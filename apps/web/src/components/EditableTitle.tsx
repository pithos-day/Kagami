import { Pencil } from 'lucide-react';
import { type FormEvent, type ReactNode, useState } from 'react';
import { t } from '../i18n/index.ts';
import { Button } from './ui/button.tsx';

type Props = {
  /** いまの名前（入力欄の最初の値） */
  value: string;
  /** 見出し（h1 など）。右に鉛筆のボタンを並べる */
  children: ReactNode;
  /** 鉛筆のボタンの名前。変えられない人には undefined（ボタンを出さない） */
  editLabel: string | undefined;
  inputLabel: string;
  submitLabel: string;
  maxLength?: number;
  /** 入力の問題（出して、確定できなくする）。空のときは出さずに確定できなくするだけでよい */
  problem?: (draft: string) => string | undefined;
  pending: boolean;
  error: Error | null;
  /** 前後の空白を除いた名前で変える。変えられたら done を呼ぶ（入力欄を閉じる） */
  onSubmit: (name: string, done: () => void) => void;
};

/**
 * 名前の見出しと、名前を変える入力欄。見出しの右の鉛筆を押すと、その場で入力欄に変わる
 * （クリップのタイトル、TV の名前、録画のフォルダの名前）
 */
export const EditableTitle = ({
  value,
  children,
  editLabel,
  inputLabel,
  submitLabel,
  maxLength,
  problem,
  pending,
  error,
  onSubmit,
}: Props) => {
  const [editing, setEditing] = useState<string>();
  if (editing === undefined) {
    return (
      <div className="flex min-w-0 items-start gap-1">
        {children}
        {editLabel !== undefined && (
          <Button
            variant="ghost"
            size="icon"
            className="shrink-0 text-muted-foreground"
            aria-label={editLabel}
            title={editLabel}
            onClick={() => setEditing(value)}
          >
            <Pencil />
          </Button>
        )}
      </div>
    );
  }
  const name = editing.trim();
  const message = problem?.(editing);
  const valid = name !== '' && message === undefined && name !== value;
  const submit = (e: FormEvent) => {
    e.preventDefault();
    if (valid) onSubmit(name, () => setEditing(undefined));
  };
  return (
    <form onSubmit={submit} className="flex min-w-0 flex-1 flex-col gap-2">
      <div className="flex flex-wrap gap-2">
        <input
          className="min-w-0 flex-1"
          value={editing}
          maxLength={maxLength}
          onChange={(e) => setEditing(e.target.value)}
          aria-label={inputLabel}
          aria-invalid={message ? true : undefined}
          // biome-ignore lint/a11y/noAutofocus: 押したボタンの代わりに出す入力欄なので、そのまま入力できるようにする
          autoFocus
        />
        <button type="submit" className="primary" disabled={!valid || pending}>
          {submitLabel}
        </button>
        <button type="button" onClick={() => setEditing(undefined)}>
          {t('common.cancel')}
        </button>
      </div>
      {message && <p className="error">{message}</p>}
      {error && <p className="error">{error.message}</p>}
    </form>
  );
};
