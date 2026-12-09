import { describe, expect, it } from 'vitest';
import { pictureRect, planeTransform } from './videoPlane.ts';

describe('pictureRect', () => {
  it('16:9 の枠はそのまま', () => {
    expect(pictureRect(1280, 720)).toEqual({ left: 0, top: 0, width: 1280, height: 720 });
  });

  it('縦に長い枠では上下に余白を空けて中央に置く', () => {
    expect(pictureRect(1280, 1000)).toEqual({ left: 0, top: 140, width: 1280, height: 720 });
  });

  it('横に長い枠では左右に余白を空ける', () => {
    expect(pictureRect(2000, 720)).toEqual({ left: 360, top: 0, width: 1280, height: 720 });
  });

  it('大きさがなければ 0', () => {
    expect(pictureRect(0, 720)).toEqual({ left: 0, top: 0, width: 0, height: 0 });
  });
});

describe('planeTransform', () => {
  const picture = { left: 0, top: 0, width: 1920, height: 1080 };
  const resolution = { width: 960, height: 540 };

  it('BML の座標を画面の大きさに直して、映像を縮めて動かす', () => {
    // よくある L 字の画面: 左上に 3/4 の大きさで置く
    expect(planeTransform(picture, resolution, { left: 0, top: 0, right: 720, bottom: 405 })).toBe(
      'translate(0px, 0px) scale(0.75, 0.75)',
    );
    expect(
      planeTransform(picture, resolution, { left: 480, top: 270, right: 960, bottom: 540 }),
    ).toBe('translate(960px, 540px) scale(0.5, 0.5)');
  });

  it('720×480 の文書は縦横で倍率が違う', () => {
    expect(
      planeTransform(
        picture,
        { width: 720, height: 480 },
        { left: 0, top: 0, right: 360, bottom: 240 },
      ),
    ).toBe('translate(0px, 0px) scale(0.5, 0.5)');
  });

  it('全面か、位置が分からなければ動かさない', () => {
    expect(
      planeTransform(picture, resolution, { left: 0, top: 0, right: 960, bottom: 540 }),
    ).toBeUndefined();
    expect(planeTransform(picture, resolution, undefined)).toBeUndefined();
  });
});
