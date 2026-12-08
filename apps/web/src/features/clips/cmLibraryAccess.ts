import { useIsAdmin } from '../auth/currentUser.ts';

/** 集めた CM の一覧を出せるか（管理者だけ）。server でも同じく確かめる */
export const useCanSeeCmLibrary = () => useIsAdmin();
