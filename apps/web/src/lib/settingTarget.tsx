import { createContext, type ReactNode, useContext } from 'react';
import type { StoredStore } from './storedStore.ts';

/**
 * 外観設定の画面が、どこの設定を読み書きするか。既定は自分の設定（ブラウザとアカウント）で、
 * TV の外観設定の画面では TV に保存した設定に差し替える（同じ設定の部品を使い回す）
 */
export type SettingTarget = {
  /** 設定の値（React のフックとして呼ぶ） */
  useValue: <T>(store: StoredStore<T>) => T;
  set: <T>(store: StoredStore<T>, value: T) => void;
};

const accountTarget: SettingTarget = {
  useValue: (store) => store.use(),
  set: (store, value) => store.set(value),
};

const SettingTargetContext = createContext<SettingTarget>(accountTarget);

export const SettingTargetProvider = ({
  target,
  children,
}: {
  target: SettingTarget;
  children: ReactNode;
}) => <SettingTargetContext.Provider value={target}>{children}</SettingTargetContext.Provider>;

/** 外観設定の画面で、いま編集している先の設定の値と、変える関数 */
export const useSetting = <T,>(store: StoredStore<T>) => {
  const target = useContext(SettingTargetContext);
  return [target.useValue(store), (value: T) => target.set(store, value)] as const;
};
