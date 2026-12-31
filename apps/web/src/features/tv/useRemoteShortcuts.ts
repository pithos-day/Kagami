import { useEffect, useRef } from 'react';
import {
  bindingFromEvent,
  commandForKey,
  isTypingTarget,
  type ShortcutBindings,
  type ShortcutCommand,
} from '../../lib/shortcuts.ts';

/**
 * リモコンのページのキーの操作。ページのどこにフォーカスがあっても（何も選んでいなくても）受ける。
 * actions で undefined の操作は、キーを奪わずにほかへ渡す。操作したら onAction を呼ぶ
 */
export const useRemoteShortcuts = ({
  enabled,
  bindings,
  actions,
  onAction,
}: {
  enabled: boolean;
  bindings: ShortcutBindings;
  actions: Partial<Record<ShortcutCommand, () => void>>;
  onAction: () => void;
}) => {
  const keyHandler = useRef<(e: KeyboardEvent) => void>(undefined);
  keyHandler.current = (e) => {
    if (!enabled || e.defaultPrevented || e.isComposing) return;
    const target = e.target as Element | null;
    // 入力欄・スライダー・ダイアログの中では、キーを奪わない
    if (isTypingTarget(target) || target?.closest?.('dialog, [role="dialog"]')) return;
    if (document.querySelector('dialog[open]')) return;
    // ボタンやリンクにフォーカスがあるときの Space と Enter は、それを押すのに使う
    const binding = bindingFromEvent(e);
    if (
      (binding === 'space' || binding === 'enter') &&
      target?.closest?.('button, a, summary, [role="button"], [role="tab"]')
    )
      return;
    const command = commandForKey(e, bindings, 'remote');
    const action = command && actions[command];
    if (!action) return;
    e.preventDefault();
    // 押し続けたときは、操作のたびに TV へ送らないよう、最初の 1 回だけにする（スクロールはさせない）
    if (e.repeat) return;
    action();
    onAction();
  };
  useEffect(() => {
    const onKey = (e: KeyboardEvent) => keyHandler.current?.(e);
    document.addEventListener('keydown', onKey);
    return () => document.removeEventListener('keydown', onKey);
  }, []);
};
