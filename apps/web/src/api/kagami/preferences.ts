import { json, request } from './request.ts';

/** ログイン中のユーザーの表示の設定（項目 → 画面がブラウザに保存するのと同じ文字列）。保存した項目だけ */
export const fetchPreferences = () => request<Record<string, string>>('/api/kagami/preferences');

/** 1 項目だけ保存する（別の端末で変えたほかの項目は上書きしない） */
export const putPreference = (key: string, value: string) =>
  request<void>(`/api/kagami/preferences/${encodeURIComponent(key)}`, json('PUT', { value }));
