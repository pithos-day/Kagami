/**
 * CM の流れないチャンネル（NHK）。CM の区間を出さず、解析も頼まない（負荷になるだけなので）。
 * halfWidthName は EPGStation のチャンネルの半角の名前。チャンネルがまだ分からなければ false（server に任せる）。
 * server の hasNoCM と同じ決め方
 */
export const hasNoCm = (channel: { halfWidthName: string } | undefined): boolean =>
  channel?.halfWidthName.startsWith('NHK') ?? false;
