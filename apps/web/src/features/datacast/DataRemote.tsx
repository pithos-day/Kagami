import { cn } from 'cn';
import { ChevronDown, ChevronLeft, ChevronRight, ChevronUp } from 'lucide-react';
import { type ReactNode, useCallback, useEffect, useRef, useState } from 'react';
import { t } from '../../i18n/index.ts';
import { createStoredFlag } from '../../lib/storedStore.ts';
import type { Remote } from './DataBroadcast.tsx';
import { digitKey, REMOTE_LABELS, RemoteKey, remoteKeyDisabledReason } from './remote.ts';

/** リモコンを開いているか。最初は開いておく（この端末だけに覚える） */
const openSetting = createStoredFlag('kagami.datacast.remoteOpen', true);

/** 押せない理由を出しておく時間 */
const NOTICE_MS = 3000;

const COLORS = [
  { key: RemoteKey.Blue, className: 'bg-blue-600 text-white' },
  { key: RemoteKey.Red, className: 'bg-red-600 text-white' },
  { key: RemoteKey.Green, className: 'bg-green-600 text-white' },
  { key: RemoteKey.Yellow, className: 'bg-yellow-400 text-black' },
] as const;

const DIGITS = Array.from({ length: 12 }, (_, i) => i + 1);

/**
 * データ放送のリモコン。データ放送を出しているあいだ、コメントリストの上（スマホでは番組情報の下）に置く。
 * 今の文書が使わないキーは押せなくし、押したら理由を出す
 */
export const DataRemote = ({ remote }: { remote: Remote }) => {
  const open = openSetting.use();
  const [notice, setNotice] = useState<string>();
  const noticeTimer = useRef<ReturnType<typeof setTimeout>>(undefined);
  useEffect(() => () => clearTimeout(noticeTimer.current), []);
  const flash = useCallback((message: string) => {
    setNotice(message);
    clearTimeout(noticeTimer.current);
    noticeTimer.current = setTimeout(() => setNotice(undefined), NOTICE_MS);
  }, []);

  const key = (code: number, content: ReactNode, className?: string) => {
    const reason = remoteKeyDisabledReason(code, remote);
    const info = REMOTE_LABELS[code];
    const label = info ? t(info.label) : String(code - digitKey(0));
    const keyboard = info ? info.keyboard : code <= digitKey(9) ? String(code - digitKey(0)) : '';
    return (
      <button
        type="button"
        aria-label={label}
        // 押せないときも理由を出すために押せるままにし、見た目だけ押せないようにする
        aria-disabled={reason !== undefined}
        title={reason ?? (keyboard ? `${label}（${keyboard}）` : label)}
        className={cn(
          'grid size-10 place-items-center rounded-lg border-0 bg-secondary p-0 text-sm font-bold text-secondary-foreground transition-opacity active:translate-y-px',
          className,
          reason !== undefined && 'opacity-35',
        )}
        onClick={() => {
          if (reason !== undefined) flash(reason);
          else remote.press(code);
        }}
      >
        {content}
      </button>
    );
  };

  const status =
    notice ??
    (!remote.loaded
      ? t('datacast.remote.loading')
      : !remote.visible
        ? t('datacast.remote.hidden')
        : undefined);

  return (
    <section className="overflow-hidden rounded-xl bg-card text-card-foreground ring-1 ring-foreground/10">
      <button
        type="button"
        className="flex w-full items-center gap-2 border-0 bg-transparent px-3 py-2.5 text-left"
        aria-expanded={open}
        onClick={() => openSetting.set(!open)}
      >
        <ChevronDown
          className={cn('size-5 shrink-0 transition-transform', open && 'rotate-180')}
          aria-hidden
        />
        <h2 className="m-0 shrink-0 text-base font-bold">{t('datacast.remote.title')}</h2>
        <span className="min-w-0 truncate text-xs text-muted-foreground" aria-live="polite">
          {status}
        </span>
      </button>
      {open && (
        <div className="flex flex-col items-center gap-2 px-3 pb-3">
          <div className="flex flex-wrap justify-center gap-x-4 gap-y-3">
            {/* d・戻る と十字キー */}
            <div className="grid grid-cols-3 gap-1.5">
              {key(RemoteKey.Data, 'd', 'font-mono text-base')}
              <span />
              {key(RemoteKey.Back, t('datacast.remote.back'), 'text-xs')}
              <span />
              {key(RemoteKey.Up, <ChevronUp className="size-5" aria-hidden />)}
              <span />
              {key(RemoteKey.Left, <ChevronLeft className="size-5" aria-hidden />)}
              {key(RemoteKey.Enter, t('datacast.remote.enter'), 'text-xs')}
              {key(RemoteKey.Right, <ChevronRight className="size-5" aria-hidden />)}
              <span />
              {key(RemoteKey.Down, <ChevronDown className="size-5" aria-hidden />)}
              <span />
            </div>
            {/* 4 色と数字 */}
            <div className="grid grid-cols-4 gap-1.5">
              {COLORS.map(({ key: code, className }) => (
                <span key={code}>
                  {key(code, REMOTE_LABELS[code] && t(REMOTE_LABELS[code].label), className)}
                </span>
              ))}
              {DIGITS.map((n) => (
                <span key={n}>{key(digitKey(n), n)}</span>
              ))}
            </div>
          </div>
          {/* タッチの端末では出さない */}
          <p className="m-0 text-xs text-muted-foreground [@media(pointer:coarse)]:hidden">
            {t('datacast.remote.keyboard')}
          </p>
        </div>
      )}
    </section>
  );
};
