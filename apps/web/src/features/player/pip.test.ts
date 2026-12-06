import { describe, expect, it } from 'vitest';
import { pipUnavailableReason } from './pip.tsx';

describe('pipUnavailableReason', () => {
  it('HTTPS でなく映像だけの PiP もなければ、HTTPS が要ると出す', () => {
    expect(
      pipUnavailableReason({ isSecureContext: false, hasDocumentPip: false, hasVideoPip: false }),
    ).toContain('HTTPS');
    expect(
      pipUnavailableReason({ isSecureContext: false, hasDocumentPip: false, hasVideoPip: true }),
    ).toBeUndefined();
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
