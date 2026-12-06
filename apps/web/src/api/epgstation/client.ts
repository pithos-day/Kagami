import createClient from 'openapi-fetch';
import { onUnauthorized } from '../kagami/request.ts';
import type { components, paths } from './schema';

type Schemas = components['schemas'];

export type Program = Schemas['ScheduleProgramItem'];
type ReserveListItem = Schemas['ReserveListItem'];

/**
 * GET /reserves/lists の実際のレスポンス。
 * 仕様では各項目が単体のオブジェクトだが、EPGStation 2.10.0 は配列を返す。
 */
export type ReserveLists = Record<'normal' | 'conflicts' | 'skips' | 'overlaps', ReserveListItem[]>;

/** proxy（本番は Caddy、開発は Vite）が /api/epg/* を EPGStation の /api/* に転送する */
export const epg = createClient<paths>({ baseUrl: '/api/epg' });

// ログインが切れたら（別の端末でパスワードを変えたなど）ログイン画面に戻す
epg.use({
  onResponse: ({ response }) => {
    if (response.status === 401) onUnauthorized();
  },
});
