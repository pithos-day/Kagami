import { useEffect } from 'react';
import { Link, useSearchParams } from 'react-router';
import type { Clip } from '../../api/kagami/clips.ts';
import { t } from '../../i18n/index.ts';
import type { Media } from '../player/HlsVideo.tsx';

/** エディタを開いている位置を残す URL のクエリ。リロードしてもエディタを開き直す */
const CLIP_PARAM = 'clip';

/** エディタを開いたときの、そのほかの値（ライブで見ていた画質と音声など）のクエリの名前 */
const extraParam = (name: string) => `${CLIP_PARAM}_${name}`;

/**
 * クリップのエディタを開いている位置（ミリ秒）と、開く・閉じる。位置は URL のクエリに残す
 * （履歴は増やさない）。extra に渡した値も一緒に残し、リロードしても同じ条件で開き直す
 */
export const useClipParam = () => {
  const [params, setParams] = useSearchParams();
  const raw = params.get(CLIP_PARAM);
  const value = raw === null ? Number.NaN : Number(raw);
  const anchor = Number.isFinite(value) ? value : undefined;
  const open = (at: number, extra: Record<string, string> = {}) =>
    setParams(
      (prev) => {
        const next = new URLSearchParams(prev);
        next.set(CLIP_PARAM, String(Math.round(at)));
        for (const [name, v] of Object.entries(extra)) next.set(extraParam(name), v);
        return next;
      },
      { replace: true },
    );
  const close = () =>
    setParams(
      (prev) => {
        const next = new URLSearchParams(prev);
        for (const key of [...next.keys()]) {
          if (key === CLIP_PARAM || key.startsWith(extraParam(''))) next.delete(key);
        }
        return next;
      },
      { replace: true },
    );
  const extra = (name: string) => params.get(extraParam(name)) ?? undefined;
  return { anchor, extra, open, close };
};

/** エディタを開いている間、プレイヤーの音を消す。閉じたら元に戻す（再生は止めない） */
export const MuteWhile = ({ media, active }: { media: Media; active: boolean }) => {
  const sound = media.sound ?? media.video;
  useEffect(() => {
    if (!active) return;
    const muted = sound.muted;
    sound.muted = true;
    return () => {
      sound.muted = muted;
    };
  }, [sound, active]);
  return null;
};

/** 全画面ならやめる（エディタのダイアログを全画面の上には出せないため） */
export const leaveFullscreen = () => {
  const doc = document as Document & { webkitExitFullscreen?: () => void };
  if (document.fullscreenElement) void document.exitFullscreen().catch(() => {});
  else doc.webkitExitFullscreen?.();
};

/** クリップを作り始めたことと、クリップのページへのリンク。プレイヤーの下に出す */
export const ClipCreatedNotice = ({ clip, onClose }: { clip: Clip; onClose: () => void }) => (
  <div className="flex flex-wrap items-center gap-3 rounded-lg bg-muted px-4 py-3 max-sm:mx-4">
    <p className="m-0 min-w-0 flex-1">{t('clip.created', { title: clip.title })}</p>
    <div className="list-actions">
      <Link className="button" to={`/clips/${clip.id}`}>
        {t('clip.created.view')}
      </Link>
      <button type="button" onClick={onClose}>
        {t('common.close')}
      </button>
    </div>
  </div>
);
