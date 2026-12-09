import { Info } from 'lucide-react';
import { Popover } from 'radix-ui';
import { type ReactNode, useState } from 'react';

/**
 * 見出しの横に置く丸に i のアイコン。説明をツールチップで出す。
 * マウスは重ねると、タッチはタップすると開く（title だけではタッチで読めない）
 */
export const InfoTip = ({ label, children }: { label: string; children: ReactNode }) => {
  const [open, setOpen] = useState(false);
  return (
    <Popover.Root open={open} onOpenChange={setOpen}>
      <Popover.Trigger
        type="button"
        aria-label={label}
        className="inline-flex shrink-0 items-center border-0 bg-transparent p-0.5 text-muted-foreground hover:text-foreground"
        onPointerEnter={(e) => e.pointerType === 'mouse' && setOpen(true)}
        onPointerLeave={(e) => e.pointerType === 'mouse' && setOpen(false)}
      >
        <Info className="size-4" aria-hidden />
      </Popover.Trigger>
      <Popover.Portal>
        <Popover.Content
          side="bottom"
          align="start"
          sideOffset={4}
          collisionPadding={8}
          onOpenAutoFocus={(e) => e.preventDefault()}
          className="z-50 max-w-80 rounded-lg bg-popover px-3 py-2 text-popover-foreground text-sm shadow-md ring-1 ring-foreground/10"
        >
          {children}
        </Popover.Content>
      </Popover.Portal>
    </Popover.Root>
  );
};
