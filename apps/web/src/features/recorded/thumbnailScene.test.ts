import { describe, expect, it } from 'vitest';
import { sceneImageUrl } from './thumbnailScene.ts';

describe('sceneImageUrl', () => {
  it('server が残した場面の画像', () => {
    expect(
      sceneImageUrl({
        state: 'ready',
        source: 'preview',
        videoFileId: 86,
        scene: { position: 1446.5, score: 40 },
        image: '/api/kagami/recorded/46/thumbnail.jpg?v=86-1446.5',
      }),
    ).toBe('/api/kagami/recorded/46/thumbnail.jpg?v=86-1446.5');
  });

  it('選べていなければ EPGStation のサムネイルにする', () => {
    expect(sceneImageUrl(undefined)).toBeUndefined();
    expect(sceneImageUrl({ state: 'pending' })).toBeUndefined();
    expect(sceneImageUrl({ state: 'waitingCm' })).toBeUndefined();
    expect(sceneImageUrl({ state: 'failed', error: 'x' })).toBeUndefined();
    expect(
      sceneImageUrl({ state: 'ready', source: 'preview', videoFileId: 86, scene: {} }),
    ).toBeUndefined();
  });
});
