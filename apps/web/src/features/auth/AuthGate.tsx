import { type FormEvent, type ReactNode, useState } from 'react';
import { useAuthStatus, useLogin, useSetup } from '../../api/kagami/auth.ts';
import { BrandIcon } from '../../components/BrandIcon.tsx';
import { Button } from '../../components/ui/button.tsx';
import {
  Card,
  CardContent,
  CardDescription,
  CardHeader,
  CardTitle,
} from '../../components/ui/card.tsx';
import { Input } from '../../components/ui/input.tsx';
import { Label } from '../../components/ui/label.tsx';
import { t } from '../../i18n/index.ts';
import { useApplyBranding, useBranding } from '../../lib/branding.ts';
import { passwordError } from '../settings/userRules.ts';
import { CurrentUserContext } from './currentUser.ts';

/** ログインしていなければログイン画面（ユーザーがまだいなければ初期設定）を出す */
export const AuthGate = ({ children }: { children: ReactNode }) => {
  const status = useAuthStatus();
  useApplyBranding();

  if (status.error) return <p className="page error">{status.error.message}</p>;
  if (status.isPending) return <p className="page muted">{t('common.loading')}</p>;
  if (!status.data.user) return <LoginForm setup={status.data.setupRequired} />;
  return (
    <CurrentUserContext.Provider value={status.data.user}>{children}</CurrentUserContext.Provider>
  );
};

const LoginForm = ({ setup }: { setup: boolean }) => {
  const login = useLogin();
  const createAdmin = useSetup();
  const mutation = setup ? createAdmin : login;
  const [name, setName] = useState('');
  const [password, setPassword] = useState('');
  const branding = useBranding();
  // ログインでは長さを見ない（server も見ない）。最初の管理者を作るときだけ先に断る
  const pwError = setup && password !== '' ? passwordError(password) : undefined;

  const submit = (e: FormEvent) => {
    e.preventDefault();
    if (pwError) return;
    mutation.mutate({ name: name.trim(), password });
  };

  return (
    <main className="flex min-h-svh items-center justify-center bg-background p-4">
      <Card className="w-full max-w-sm">
        <CardHeader className="items-center text-center">
          <BrandIcon className="mx-auto mb-2 size-10" />
          <CardTitle className="text-xl">{branding.name}</CardTitle>
          <CardDescription>
            {setup ? t('login.setup.description') : t('login.description')}
          </CardDescription>
        </CardHeader>
        <CardContent>
          <form className="flex flex-col gap-4" onSubmit={submit}>
            <div className="flex flex-col gap-2">
              <Label htmlFor="login-name">{t('login.name')}</Label>
              <Input
                id="login-name"
                autoComplete="username"
                value={name}
                required
                onChange={(e) => setName(e.target.value)}
              />
            </div>
            <div className="flex flex-col gap-2">
              <Label htmlFor="login-password">
                {t('login.password')}
                {setup && <span className="text-muted-foreground">{t('login.password.rule')}</span>}
              </Label>
              <Input
                id="login-password"
                type="password"
                autoComplete={setup ? 'new-password' : 'current-password'}
                value={password}
                required
                aria-invalid={pwError ? true : undefined}
                onChange={(e) => setPassword(e.target.value)}
              />
              {pwError && <p className="text-sm text-destructive">{pwError}</p>}
            </div>
            {mutation.error && <p className="text-sm text-destructive">{mutation.error.message}</p>}
            <Button
              type="submit"
              size="lg"
              className="w-full"
              disabled={mutation.isPending || pwError !== undefined}
            >
              {setup ? t('login.setup.submit') : t('login.submit')}
            </Button>
          </form>
        </CardContent>
      </Card>
    </main>
  );
};
