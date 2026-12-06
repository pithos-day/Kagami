import { type FormEvent, type ReactNode, useEffect, useRef } from 'react';
import { t } from '../i18n/index.ts';

type Props = {
  title: string;
  /** 本文。説明の文は <p className="program-dialog-meta"> で包む。入力欄も置ける */
  children?: ReactNode;
  confirmLabel: string;
  /** 削除など取り消せない操作。確定のボタンを赤くする */
  danger?: boolean;
  /** 入力が足りないときなど、確定できないあいだは true */
  confirmDisabled?: boolean;
  onConfirm: () => void;
  onCancel: () => void;
};

/**
 * ブラウザの confirm・prompt の代わりのダイアログ。出すときだけ描画する（`{target && <ConfirmDialog …/>}`）。
 * Esc や背景のクリックはやめる扱い。開いたら data-autofocus の付いた要素にフォーカスを置く。
 * 付いていなければ、誤って確定しないよう「やめる」に置く
 */
export const ConfirmDialog = ({
  title,
  children,
  confirmLabel,
  danger,
  confirmDisabled,
  onConfirm,
  onCancel,
}: Props) => {
  const ref = useRef<HTMLDialogElement>(null);

  useEffect(() => {
    const dialog = ref.current;
    if (!dialog) return;
    if (!dialog.open) dialog.showModal();
    const target =
      dialog.querySelector<HTMLElement>('[data-autofocus]') ??
      dialog.querySelector<HTMLElement>('[data-cancel]');
    target?.focus();
  }, []);

  const submit = (e: FormEvent) => {
    e.preventDefault();
    if (!confirmDisabled) onConfirm();
  };

  return (
    // biome-ignore lint/a11y/useKeyWithClickEvents: キーボードでは Esc で閉じられる（dialog の既定の動き）
    <dialog
      ref={ref}
      className="program-dialog confirm-dialog"
      aria-labelledby="confirm-dialog-title"
      onClose={onCancel}
      // 背景（dialog の外側）を押したらやめる。内側の余白を押したときは閉じない
      onClick={(e) => {
        const r = e.currentTarget.getBoundingClientRect();
        const inside =
          e.clientX >= r.left &&
          e.clientX <= r.right &&
          e.clientY >= r.top &&
          e.clientY <= r.bottom;
        if (e.target === e.currentTarget && !inside) onCancel();
      }}
    >
      <form onSubmit={submit} className="flex flex-col gap-3">
        <h2 id="confirm-dialog-title">{title}</h2>
        {children}
        <footer className="program-dialog-actions">
          <button type="button" data-cancel onClick={onCancel}>
            {t('common.cancel')}
          </button>
          <button
            type="submit"
            className={danger ? 'danger' : 'primary'}
            disabled={confirmDisabled}
          >
            {confirmLabel}
          </button>
        </footer>
      </form>
    </dialog>
  );
};
