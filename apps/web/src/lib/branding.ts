import { useQuery } from '@tanstack/react-query';
import { useEffect } from 'react';
import { request } from '../api/kagami/request.ts';

/**
 * 画面に出すアプリ名とアイコン、「このアプリについて」を出すか。
 * サーバーの設定（APP_NAME・APP_ICON・APP_ABOUT）で変えられる
 */
export type Branding = {
  /** 読み込み中は空文字（既定の名前を一瞬出さないように） */
  name: string;
  iconUrl: string | undefined;
  /** 「このアプリについて」のページを出すか。読み込み中は undefined */
  about: boolean | undefined;
};

const ICON_URL = '/api/kagami/branding/icon';

export const useBranding = (): Branding => {
  const query = useQuery({
    queryKey: ['branding'],
    queryFn: () =>
      request<{ name: string; customIcon: boolean; about: boolean }>('/api/kagami/branding'),
    staleTime: Number.POSITIVE_INFINITY,
  });
  return {
    name: query.data?.name ?? '',
    iconUrl: query.data?.customIcon ? ICON_URL : undefined,
    about: query.data?.about,
  };
};

/**
 * タブの名前を設定に合わせる。
 * ファビコンとホーム画面のアイコンは、proxy が index.html の URL のまま差し替えたものを返すので、ここでは触らない
 */
export const useApplyBranding = () => {
  const { name } = useBranding();
  useEffect(() => {
    if (name) document.title = name;
  }, [name]);
};
