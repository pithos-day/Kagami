import { cn } from 'cn';
import { ChevronDown, ChevronLeft, ChevronRight, ChevronUp } from 'lucide-react';
import { type ReactNode, useCallback, useEffect, useRef, useState } from 'react';
import { t } from '../../i18n/index.ts';
import { useShortcutBindings } from '../../lib/shortcutSetting.ts';
import { bindingLabel } from '../../lib/shortcuts.ts';
import { createStoredFlag } from '../../lib/storedStore.ts';
import type { Remote } from './DataBroadcast.tsx';
import {
  dataButtonAction,
  digitKey,
  REMOTE_LABELS,
  RemoteKey,
  remoteKeyCommand,
  remoteKeyDisabledReason,
} from './remote.ts';

/** リモコンのボタンを並べているか。最初はたたんでおく（この端末だけに覚える） */
const expandedSetting = createStoredFlag('kagami.datacast.remoteExpanded');

/** 押せない理由を出しておく時間 */
const NOTICE_MS = 3000;

const COLORS = [
  { key: RemoteKey.Blue, className: 'bg-blue-600 text-white' },
  { key: RemoteKey.Red, className: 'bg-red-600 text-white' },
  { key: RemoteKey.Green, className: 'bg-green-600 text-white' },
  { key: RemoteKey.Yellow, className: 'bg-yellow-400 text-black' },
] as const;

const DIGITS = Array.from({ length: 12 }, (_, i) => i + 1);

/** 見出しの行の d ボタンの説明（データ放送を出す、しまう、隠れている文書に d を押す） */
const dataActionLabel = (action: ReturnType<typeof dataButtonAction>) => {
  if (action === 'open') return t('datacast.show');
  if (action === 'close') return t('datacast.hide');
  return t('datacast.remote.hidden');
};

/** データ放送の文書の状態の説明（読み込み中、隠れている）。出していないときと、見えているときは undefined */
const remoteStatus = (remote: Remote | undefined) => {
  if (!remote) return undefined;
  if (!remote.loaded) return t('datacast.remote.loading');
  if (!remote.visible) return t('datacast.remote.hidden');
  return undefined;
};

/**
 * データ放送のリモコン。ライブを見ているあいだ、コメントリストの上（スマホでは番組情報の下）に置く。
 * データ放送の出し入れも、見出しの行の d ボタンで行う（dataButtonAction）。
 * 押せないボタン（データ放送のない番組の d、今の文書が使わないキーなど）は薄くし、押したら理由を出す
 * - remote: データ放送を出しているあいだの文書の状態と、キーを押す関数。出していなければ undefined
 * - disabledReason: データ放送を出せない理由
 * - keyboard: キーボードでも操作できることを出すか（TV のリモコンでは、キーボードの操作はないので出さない）
 */
export const DataRemote = ({
  remote,
  disabledReason,
  onOpenChange,
  keyboard = true,
}: {
  remote: Remote | undefined;
  disabledReason: string | undefined;
  onOpenChange: (open: boolean) => void;
  keyboard?: boolean;
}) => {
  const expanded = expandedSetting.use();
  const bindings = useShortcutBindings();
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
    const name = REMOTE_LABELS[code];
    const label = name ? t(name) : String(code - digitKey(0));
    // キーボードで押せるときは、いま割り当てているキーを添える
    const command = keyboard ? remoteKeyCommand(code) : undefined;
    const binding = command && bindings[command][0];
    return (
      <button
        type="button"
        aria-label={label}
        // 押せないときも理由を出すために押せるままにし、見た目だけ押せないようにする
        aria-disabled={reason !== undefined}
        title={reason ?? (binding ? `${label}（${bindingLabel(binding)}）` : label)}
        className={cn(
          'grid size-10 place-items-center rounded-lg border-0 bg-secondary p-0 text-sm font-bold text-secondary-foreground transition-opacity active:translate-y-px',
          className,
          reason !== undefined && 'opacity-35',
        )}
        onClick={() => {
          if (reason !== undefined) flash(reason);
          else remote?.press(code);
        }}
      >
        {content}
      </button>
    );
  };

  const dataAction = dataButtonAction(remote);
  const pressData = () => {
    if (disabledReason !== undefined) return flash(disabledReason);
    switch (dataAction) {
      case 'open':
        onOpenChange(true);
        expandedSetting.set(true);
        break;
      case 'close':
        onOpenChange(false);
        break;
      case 'press':
        remote?.press(RemoteKey.Data);
        break;
    }
  };
  const dataLabel = disabledReason ?? dataActionLabel(dataAction);
  const status = notice ?? disabledReason ?? remoteStatus(remote);

  return (
    <section className="overflow-hidden rounded-xl bg-card text-card-foreground ring-1 ring-foreground/10">
      <div className="flex items-center gap-1 py-1.5 pr-2 pl-3">
        <button
          type="button"
          className="flex min-w-0 flex-1 items-center gap-2 border-0 bg-transparent p-0 py-1 text-left"
          aria-expanded={expanded}
          title={expanded ? t('datacast.remote.collapse') : t('datacast.remote.expand')}
          onClick={() => expandedSetting.set(!expanded)}
        >
          <ChevronDown
            className={cn('size-5 shrink-0 transition-transform', expanded && 'rotate-180')}
            aria-hidden
          />
          <h2 className="m-0 shrink-0 text-base font-bold">{t('datacast.remote.title')}</h2>
          <span className="min-w-0 truncate text-xs text-muted-foreground" aria-live="polite">
            {status}
          </span>
        </button>
        {/* d ボタン。出しているあいだは押した見た目にする */}
        <button
          type="button"
          aria-label={dataLabel}
          aria-pressed={disabledReason === undefined ? remote !== undefined : undefined}
          aria-disabled={disabledReason !== undefined}
          title={dataLabel}
          className={cn(
            'grid h-8 shrink-0 place-items-center rounded-lg border-0 px-3 font-mono text-base font-bold transition-opacity active:translate-y-px',
            remote
              ? 'bg-primary text-primary-foreground'
              : 'bg-secondary text-secondary-foreground',
            disabledReason !== undefined && 'opacity-35',
          )}
          onClick={pressData}
        >
          d
        </button>
      </div>
      {expanded && (
        <div className="flex flex-col items-center gap-2 px-3 pb-3">
          <div className="flex flex-wrap justify-center gap-x-4 gap-y-3">
            {/* 十字キーと戻る */}
            <div className="grid grid-cols-3 content-center gap-1.5">
              <span />
              {key(RemoteKey.Up, <ChevronUp className="size-5" aria-hidden />)}
              {key(RemoteKey.Back, t('datacast.remote.back'), 'text-xs')}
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
                  {key(code, REMOTE_LABELS[code] && t(REMOTE_LABELS[code]), className)}
                </span>
              ))}
              {DIGITS.map((n) => (
                <span key={n}>{key(digitKey(n), n)}</span>
              ))}
            </div>
          </div>
          {/* タッチの端末では出さない */}
          {keyboard && (
            <p className="m-0 text-xs text-muted-foreground [@media(pointer:coarse)]:hidden">
              {t('datacast.remote.keyboard')}
            </p>
          )}
        </div>
      )}
    </section>
  );
};
