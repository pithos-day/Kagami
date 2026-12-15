/**
 * 試験的な機能を出すかどうか。管理者がアプリ全体で有効にし（enabled）、
 * そのうえでユーザーが表示すると選んだ（show）ときだけ出す。
 * enabled がまだ読めていない（undefined）ときは出さない
 */
export const isExperimentalShown = (enabled: boolean | undefined, show: boolean) =>
  enabled === true && show;

/**
 * 「試験的な機能を表示する」を押せない理由。管理者がアプリ全体で有効にしていないときだけ返す。
 * 管理者には同じページの下にある有効にする設定へ案内し、一般ユーザーには管理者に任せると伝える。
 * enabled がまだ読めていない（undefined）ときは止めない
 */
export const experimentalShowBlocked = (
  enabled: boolean | undefined,
  isAdmin: boolean,
): 'admin' | 'user' | undefined => {
  if (enabled !== false) return undefined;
  return isAdmin ? 'admin' : 'user';
};

/**
 * 今ある試験的な機能（`useExperimental` で出し分けている機能の名前）。試験的な機能を足したらここにも書き、
 * 試験的な機能から外したら消す。空のあいだは、押しても何も変わらないので設定のページを出さない
 */
export const EXPERIMENTAL_FEATURES: readonly string[] = [];

/** 試験的な機能の設定のページを出すか。試験的な機能が 1 つもないときは出さない */
export const hasExperimentalFeatures = (features: readonly string[] = EXPERIMENTAL_FEATURES) =>
  features.length > 0;
