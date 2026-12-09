import type { ComponentPMT } from 'web-bml/protocol';
import { t } from '../../i18n/index.ts';

/** BML の最初の文書を載せる ES の component_tag（ワンセグ以外） */
const ENTRY_COMPONENT = 0x40;

/** PMT にデータ放送（BML）の入り口の ES があるか */
export const hasDataBroadcast = (components: readonly ComponentPMT[]) =>
  components.some((c) => c.componentId === ENTRY_COMPONENT && c.bxmlInfo !== undefined);

/** データ放送を開いてからの受信の状態 */
export type DatacastStatus =
  /** まだ開いていない */
  | { kind: 'idle' }
  /** つないで PMT を待っている */
  | { kind: 'waiting' }
  /** PMT が届いた */
  | { kind: 'received'; hasData: boolean }
  /** このセッションでは受け取れない（サーバーの返した理由） */
  | { kind: 'unavailable'; error: string };

/**
 * データ放送のボタンを押せない理由。押せるなら undefined。
 * まだ PMT が届いていないあいだは止めない（開いてみないと分からない）
 */
export const datacastDisabledReason = (
  datacastUrl: string | undefined,
  status: DatacastStatus,
): string | undefined => {
  if (datacastUrl === undefined) return t('datacast.unavailable.notLive');
  if (status.kind === 'unavailable') return status.error;
  if (status.kind === 'received' && !status.hasData) return t('datacast.unavailable.noData');
  return undefined;
};
