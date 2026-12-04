import type { ReactNode } from 'react';
import {
  Card,
  CardContent,
  CardDescription,
  CardFooter,
  CardHeader,
  CardTitle,
} from './ui/card.tsx';

/** 設定のページの 1 区切り。見出しと説明、中身、下に操作（保存ボタンなど）を置く */
export const SettingsPanel = ({
  title,
  description,
  footer,
  children,
}: {
  title: string;
  description?: ReactNode;
  footer?: ReactNode;
  children: ReactNode;
}) => (
  <Card className="gap-0 py-0">
    <CardHeader className="border-b py-4">
      <CardTitle className="text-base font-semibold">{title}</CardTitle>
      {description && <CardDescription>{description}</CardDescription>}
    </CardHeader>
    <CardContent className="flex flex-col gap-5 py-5">{children}</CardContent>
    {footer && (
      <CardFooter className="justify-end gap-2 border-t bg-muted/40 py-3">{footer}</CardFooter>
    )}
  </Card>
);

/** 設定のページ。見出しの下にパネルを縦に並べる */
export const SettingsPage = ({
  title,
  description,
  children,
}: {
  title: string;
  description?: ReactNode;
  children: ReactNode;
}) => (
  <section className="page mx-auto flex w-full max-w-3xl flex-col gap-6">
    <div>
      <h1 className="m-0 text-2xl font-bold">{title}</h1>
      {description && <p className="muted mt-1 text-sm">{description}</p>}
    </div>
    {children}
  </section>
);
