import {
  createContext,
  type ReactNode,
  type Ref,
  useContext,
  useEffect,
  useLayoutEffect,
  useRef,
  useState,
} from 'react';
import { createPortal } from 'react-dom';
import { t } from '../../i18n/index.ts';

/** window（小窓の window も同じ形） */
type View = Window & typeof globalThis;

type DocumentPictureInPicture = {
  requestWindow: (options?: { width?: number; height?: number }) => Promise<View>;
};

declare global {
  interface Window {
    documentPictureInPicture?: DocumentPictureInPicture;
  }
}

/**
 * ピクチャー イン ピクチャーを使えないときの理由。使えれば undefined。
 * Document Picture-in-Picture（字幕・コメント・操作部ごと小窓に出せる）がなければ、video だけの PiP を使う
 */
export const pipUnavailableReason = (env: {
  isSecureContext: boolean;
  hasDocumentPip: boolean;
  hasVideoPip: boolean;
}) => {
  // 映像だけの PiP は HTTP でも使える。Document Picture-in-Picture は HTTPS のときだけある
  if (env.hasDocumentPip || env.hasVideoPip) return undefined;
  return env.isSecureContext ? t('player.pip.unsupported') : t('player.pip.insecure');
};

const currentPipUnavailable = () =>
  pipUnavailableReason({
    isSecureContext: window.isSecureContext,
    hasDocumentPip: window.documentPictureInPicture !== undefined,
    hasVideoPip: document.pictureInPictureEnabled === true,
  });

type Pip = {
  /** 小窓で再生しているか */
  active: boolean;
  /** 使えないときの理由 */
  unavailable: string | undefined;
  /** 小窓を開く・閉じる。開けなかったときは理由を返す */
  toggle: (video: HTMLVideoElement) => Promise<string | undefined>;
  /** プレイヤーがいまいる window（小窓に出しているときは小窓の window） */
  view: View;
};

const PipContext = createContext<Pip | undefined>(undefined);

/** プレイヤーの中から、ピクチャー イン ピクチャーを操作する */
export const usePip = () => useContext(PipContext);

/** プレイヤーがいまいる window。小窓に出すと変わるので、requestAnimationFrame などはこちらのものを使う */
export const usePlayerView = (): View => useContext(PipContext)?.view ?? window;

/** ページのスタイルとテーマを小窓にも写す */
const copyStyles = (target: Document) => {
  for (const sheet of document.styleSheets) {
    const owner = sheet.ownerNode;
    if (owner instanceof HTMLLinkElement) {
      const link = target.createElement('link');
      link.rel = 'stylesheet';
      link.href = owner.href;
      target.head.append(link);
      continue;
    }
    try {
      const style = target.createElement('style');
      style.textContent = [...sheet.cssRules].map((rule) => rule.cssText).join('\n');
      target.head.append(style);
    } catch {
      // 読めないスタイルは写さない
    }
  }
  target.documentElement.className = document.documentElement.className;
  for (const { name, value } of document.documentElement.attributes) {
    if (name !== 'class') target.documentElement.setAttribute(name, value);
  }
  target.body.className = 'pip-body';
};

/**
 * プレイヤーの枠（.player）。中身は別に作った要素（host）に描いておき、
 * ピクチャー イン ピクチャーのときは host ごと小窓へ移す。React のイベントは host に付いているので、
 * 移しても操作部はそのまま動き、video も作り直さないので再生が途切れない
 */
export const PlayerFrame = ({
  ref,
  children,
}: {
  ref?: Ref<HTMLDivElement>;
  children: ReactNode;
}) => {
  const [host] = useState(() => document.createElement('div'));
  const slotRef = useRef<HTMLDivElement>(null);
  const [pipWindow, setPipWindow] = useState<View>();
  const [videoPip, setVideoPip] = useState(false);

  useLayoutEffect(() => {
    slotRef.current?.append(host);
    return () => host.remove();
  }, [host]);

  // 枠を閉じたら（ページを移ったら）小窓も閉じる
  useEffect(() => () => pipWindow?.close(), [pipWindow]);

  const toggle = async (video: HTMLVideoElement) => {
    if (pipWindow) {
      pipWindow.close();
      return undefined;
    }
    if (document.pictureInPictureElement) {
      await document.exitPictureInPicture().catch(() => {});
      return undefined;
    }
    const unavailable = currentPipUnavailable();
    if (unavailable) return unavailable;
    try {
      const api = window.documentPictureInPicture;
      if (!api) {
        // Document Picture-in-Picture がなければ、映像だけを小窓に出す
        await video.requestPictureInPicture();
        setVideoPip(true);
        video.addEventListener('leavepictureinpicture', () => setVideoPip(false), {
          once: true,
        });
        return undefined;
      }
      const rect = host.getBoundingClientRect();
      const win = await api.requestWindow({
        width: Math.round(rect.width) || 640,
        height: Math.round(rect.height) || 360,
      });
      copyStyles(win.document);
      win.document.body.append(host);
      win.addEventListener(
        'pagehide',
        () => {
          slotRef.current?.append(host);
          setPipWindow(undefined);
        },
        { once: true },
      );
      setPipWindow(win);
      return undefined;
    } catch (error) {
      return t('player.pip.failed', {
        reason: error instanceof Error ? error.message : String(error),
      });
    }
  };

  const value: Pip = {
    active: pipWindow !== undefined || videoPip,
    unavailable: currentPipUnavailable(),
    toggle,
    view: pipWindow ?? window,
  };

  return (
    <PipContext.Provider value={value}>
      <div ref={slotRef} />
      {pipWindow && (
        <div className="player player-placeholder flex-col gap-3 text-white">
          <p className="m-0">{t('player.pip.playing')}</p>
          <button
            type="button"
            className="rounded-full border border-white/40 bg-transparent px-4 py-1.5 text-sm text-white hover:bg-white/15"
            onClick={() => pipWindow.close()}
          >
            {t('player.pip.back')}
          </button>
        </div>
      )}
      {createPortal(
        <div className="player" ref={ref}>
          {children}
        </div>,
        host,
      )}
    </PipContext.Provider>
  );
};
