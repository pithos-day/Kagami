import { describe, expect, it } from 'vitest';
import { pipUnavailableReason } from './pip.tsx';

describe('pipUnavailableReason', () => {
  it('HTTPS でなければ使えない', () => {
    expect(
      pipUnavailableReason({ isSecureContext: false, hasDocumentPip: true, hasVideoPip: true }),
    ).toContain('HTTPS');
  });

  it('どちらの PiP もなければ使えない', () => {
    expect(
      pipUnavailableReason({ isSecureContext: true, hasDocumentPip: false, hasVideoPip: false }),
    ).toContain('対応していません');
  });

  it('映像だけの PiP があれば使える', () => {
    expect(
      pipUnavailableReason({ isSecureContext: true, hasDocumentPip: false, hasVideoPip: true }),
    ).toBeUndefined();
  });
});
