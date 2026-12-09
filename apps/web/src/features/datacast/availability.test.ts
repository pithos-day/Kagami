import { describe, expect, it } from 'vitest';
import type { ComponentPMT } from 'web-bml/protocol';
import { t } from '../../i18n/index.ts';
import { datacastDisabledReason, hasDataBroadcast } from './availability.ts';

const bxml = { transmissionFormat: 0, entryPointFlag: true };
const component = (componentId: number, data: boolean): ComponentPMT => ({
  pid: 0x100 + componentId,
  componentId,
  streamType: data ? 0x0d : 0x02,
  bxmlInfo: data ? bxml : undefined,
});

describe('hasDataBroadcast', () => {
  it('入り口（component_tag 0x40）の BML があればある', () => {
    expect(hasDataBroadcast([component(0x00, false), component(0x40, true)])).toBe(true);
  });

  it('入り口がなければない（ほかのカルーセルだけ、映像と音声だけ）', () => {
    expect(hasDataBroadcast([component(0x00, false), component(0x60, true)])).toBe(false);
    expect(hasDataBroadcast([component(0x00, false), component(0x10, false)])).toBe(false);
  });
});

describe('datacastDisabledReason', () => {
  const url = '/api/play/sessions/a/datacast';

  it('ライブでなければ押せない', () => {
    expect(datacastDisabledReason(undefined, { kind: 'idle' })).toBe(
      t('datacast.unavailable.notLive'),
    );
  });

  it('開く前と PMT を待っているあいだは押せる', () => {
    expect(datacastDisabledReason(url, { kind: 'idle' })).toBeUndefined();
    expect(datacastDisabledReason(url, { kind: 'waiting' })).toBeUndefined();
  });

  it('PMT にデータ放送がなければ押せない', () => {
    expect(datacastDisabledReason(url, { kind: 'received', hasData: false })).toBe(
      t('datacast.unavailable.noData'),
    );
    expect(datacastDisabledReason(url, { kind: 'received', hasData: true })).toBeUndefined();
  });

  it('受け取れないときはサーバーの理由を出す', () => {
    expect(datacastDisabledReason(url, { kind: 'unavailable', error: 'x' })).toBe('x');
  });
});
