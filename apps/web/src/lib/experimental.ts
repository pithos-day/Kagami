/**
 * 試験的な機能を出すかどうか。管理者がアプリ全体で有効にし（enabled）、
 * そのうえでユーザーが表示すると選んだ（show）ときだけ出す。
 * enabled がまだ読めていない（undefined）ときは出さない
 */
export const isExperimentalShown = (enabled: boolean | undefined, show: boolean) =>
  enabled === true && show;
