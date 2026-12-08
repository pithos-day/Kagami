import { useExperimentalSettings } from '../../api/kagami/experimental.ts';
import { useIsAdmin } from '../auth/currentUser.ts';

/** 集めた CM の一覧を出せるか（管理者で、試験的な機能を有効にしている）。server でも同じく確かめる */
export const useCanSeeCmLibrary = () => {
  const isAdmin = useIsAdmin();
  const experimental = useExperimentalSettings();
  return isAdmin && experimental.data?.enabled === true;
};
