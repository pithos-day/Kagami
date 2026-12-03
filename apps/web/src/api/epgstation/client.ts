import createClient from 'openapi-fetch';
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

type StreamNames = { hls?: string[] };

/**
 * GET /config の streamConfig の実際の形。
 * 仕様では live 直下に形式が並ぶが、EPGStation 2.10.0 は live.ts の下に返す。
 */
export type StreamConfig = {
  live?: { ts?: StreamNames } & StreamNames;
  recorded?: { ts?: StreamNames; encoded?: StreamNames };
};
