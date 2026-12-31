import { QueryClientProvider } from '@tanstack/react-query';
import { StrictMode } from 'react';
import { createRoot } from 'react-dom/client';
import { RouterProvider } from 'react-router';
// フォントは Gen Interface JP（SIL OFL 1.1）。使う太さだけ読み込み、文字は unicode-range で必要な分だけ取る
import 'gen-interface-jp/400.css';
import 'gen-interface-jp/500.css';
import 'gen-interface-jp/600.css';
import 'gen-interface-jp/700.css';
import './index.css';
import { t } from './i18n/index.ts';
import { watchLoadFailure } from './lib/loadFailure.ts';
import { initTheme } from './lib/theme.ts';
import { queryClient } from './queryClient.ts';
import { router } from './router.tsx';

initTheme();
watchLoadFailure();

const root = document.getElementById('root');
if (!root) throw new Error(t('error.noRoot'));

createRoot(root).render(
  <StrictMode>
    <QueryClientProvider client={queryClient}>
      <RouterProvider router={router} />
    </QueryClientProvider>
  </StrictMode>,
);
