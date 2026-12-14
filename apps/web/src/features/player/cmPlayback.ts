import { type RefObject, useEffect, useMemo, useRef } from 'react';
import type { Span } from '../../lib/cmDetect.ts';
import {
  type CmEffect,
  cmFactors,
  createCmAutoSkip,
  isInCm,
  type ScaledVolume,
} from '../../lib/cmEffect.ts';

/**
 * CM の区間を再生しているあいだの処理（自動スキップと、音量・明るさ）。手元のプレイヤーと TV の視聴用ページで使う
 */

/** CM の自動スキップで、CM に入ったかをどれだけの間隔で見直すか */
const CM_AUTO_SKIP_INTERVAL_MS = 250;

/**
 * CM の自動スキップ。再生中に「CM をスキップ」を出せる位置（cmSkipTarget）に来たら、すぐに CM の終わりへ飛ぶ。
 * 同じ CM は 1 回だけ飛ばす（飛ばしたあとに自分で戻ったら見せる）。止めているときは飛ばない。
 * cm がなければ（設定がオフ・CM の流れないチャンネル）何もしない
 */
export const useCmAutoSkip = (
  video: HTMLVideoElement,
  cm: readonly Span[] | undefined,
  target: () => { to: number; skip: () => void } | undefined,
  onSkipped: () => void,
) => {
  const latest = useRef({ target, onSkipped });
  latest.current = { target, onSkipped };
  // 飛ばした CM は、画質を変えたり CM の区間を読み直したりしても覚えておく
  const next = useMemo(createCmAutoSkip, []);
  const enabled = !!cm?.length;
  useEffect(() => {
    if (!enabled) return;
    const check = () => {
      if (video.paused || video.seeking) return;
      const found = latest.current.target();
      if (found && next(found.to) !== undefined) {
        found.skip();
        latest.current.onSkipped();
      }
    };
    check();
    const id = setInterval(check, CM_AUTO_SKIP_INTERVAL_MS);
    video.addEventListener('playing', check);
    return () => {
      clearInterval(id);
      video.removeEventListener('playing', check);
    };
  }, [video, enabled, next]);
};

/** CM の区間の音量と明るさを、どれだけの間隔で見直すか（CM に入ってすぐ下げる） */
const CM_EFFECT_INTERVAL_MS = 250;

/**
 * CM の区間を再生している間、音量と映像の明るさを設定の割合にする。CM を出ると戻す。
 * cm がない（CM の流れないチャンネル）か、どちらも 100 % なら何もしない
 */
export const useCmEffect = (
  video: HTMLVideoElement,
  scaled: ScaledVolume,
  cm: readonly Span[] | undefined,
  effect: CmEffect,
  position: RefObject<() => number | undefined>,
) => {
  useEffect(() => {
    if (!cm?.length || (effect.volume === 100 && effect.brightness === 100)) return;
    const update = () => {
      const factors = cmFactors(effect, isInCm(cm, position.current()));
      scaled.setFactor(factors.volume);
      video.style.filter = factors.brightness < 1 ? `brightness(${factors.brightness})` : '';
    };
    update();
    const id = setInterval(update, CM_EFFECT_INTERVAL_MS);
    video.addEventListener('seeked', update);
    return () => {
      clearInterval(id);
      video.removeEventListener('seeked', update);
      scaled.setFactor(1);
      video.style.filter = '';
    };
  }, [video, scaled, cm, effect, position]);
};
