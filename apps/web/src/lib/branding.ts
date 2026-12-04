import { useQuery } from '@tanstack/react-query';
import { useEffect } from 'react';
import { request } from '../api/kagami/auth.ts';

/**
 * 画面に出すアプリ名とアイコン、「このアプリについて」を出すか。
 * サーバーの設定（APP_NAME・APP_ICON・APP_ABOUT）で変えられる
 */
export type Branding = {
  name: string;
  iconUrl: string | undefined;
  /** 「このアプリについて」のページを出すか。読み込み中は undefined */
  about: boolean | undefined;
};

const DEFAULT_NAME = 'Kagami';
const ICON_URL = '/api/kagami/branding/icon';

export const useBranding = (): Branding => {
  const query = useQuery({
    queryKey: ['branding'],
    queryFn: () =>
      request<{ name: string; customIcon: boolean; about: boolean }>('/api/kagami/branding'),
    staleTime: Number.POSITIVE_INFINITY,
  });
  return {
    name: query.data?.name || DEFAULT_NAME,
    iconUrl: query.data?.customIcon ? ICON_URL : undefined,
    about: query.data?.about,
  };
};

/** タブの名前とファビコン・ホーム画面のアイコンを設定に合わせる */
export const useApplyBranding = () => {
  const { name, iconUrl } = useBranding();
  useEffect(() => {
    document.title = name;
  }, [name]);
  useEffect(() => {
    if (!iconUrl) return;
    for (const link of document.querySelectorAll<HTMLLinkElement>(
      'link[rel="icon"], link[rel="apple-touch-icon"]',
    )) {
      link.removeAttribute('type');
      link.href = iconUrl;
    }
  }, [iconUrl]);
};
