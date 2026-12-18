import { cn } from 'cn';
import { Plus, RotateCcw, X } from 'lucide-react';
import { useEffect, useState } from 'react';
import { SettingsPage, SettingsPanel } from '../../components/SettingsPanel.tsx';
import { Button } from '../../components/ui/button.tsx';
import { t } from '../../i18n/index.ts';
import type { MessageKey } from '../../i18n/ja.ts';
import { shortcutSetting, useShortcutBindings } from '../../lib/shortcutSetting.ts';
import {
  bindingConflict,
  bindingFromEvent,
  bindingLabel,
  bindingParts,
  bindingRejectReason,
  MAX_KEYS_PER_COMMAND,
  type ShortcutBindings,
  type ShortcutCommand,
  shortcutDef,
  withBindings,
} from '../../lib/shortcuts.ts';

const GROUPS: readonly {
  title: MessageKey;
  commands: readonly ShortcutCommand[];
  /** 使う場所を行ごとに出さない（グループの見出しで分かる） */
  hideScope?: boolean;
}[] = [
  {
    title: 'keyboard.group.playback',
    commands: ['playPause', 'seekBack', 'seekForward', 'live', 'skipCm'],
  },
  {
    title: 'keyboard.group.sound',
    commands: ['volumeUp', 'volumeDown', 'mute', 'captions', 'comments'],
  },
  { title: 'keyboard.group.player', commands: ['fullscreen', 'pip', 'screenshot', 'clip'] },
  {
    title: 'keyboard.group.datacast',
    hideScope: true,
    commands: [
      'dataUp',
      'dataDown',
      'dataLeft',
      'dataRight',
      'dataEnter',
      'dataBack',
      'dataBlue',
      'dataRed',
      'dataGreen',
      'dataYellow',
    ],
  },
  {
    title: 'keyboard.group.datacastDigits',
    hideScope: true,
    commands: [
      'data0',
      'data1',
      'data2',
      'data3',
      'data4',
      'data5',
      'data6',
      'data7',
      'data8',
      'data9',
      'data10',
      'data11',
      'data12',
    ],
  },
];

/** キーを待っている操作と、置き換えるキーの位置（new なら足す） */
type Recording = { command: ShortcutCommand; index: number | 'new' };

/** キーボードのショートカットの設定。操作ごとにキーを変える・足す・外す */
export const KeyboardPage = () => {
  const overrides = shortcutSetting.use();
  const bindings = useShortcutBindings();
  const [recording, setRecording] = useState<Recording>();
  const [error, setError] = useState<{ command: ShortcutCommand; message: string }>();

  const save = (command: ShortcutCommand, keys: readonly string[]) =>
    shortcutSetting.set(withBindings(shortcutSetting.get(), command, keys));

  /** 押したキーを割り当てる。割り当てられなければ理由を出して、キーを待ち続ける */
  const assign = ({ command, index }: Recording, binding: string) => {
    const keys = bindings[command];
    const fail = (message: string) => setError({ command, message });
    const label = bindingLabel(binding);
    const reject = bindingRejectReason(binding);
    if (reject) return fail(t(reject));
    if (keys.some((k, i) => k === binding && i !== index))
      return fail(t('keyboard.duplicate', { key: label }));
    const conflict = bindingConflict(bindings, command, binding);
    if (conflict)
      return fail(t('keyboard.conflict', { key: label, command: t(shortcutDef(conflict).label) }));
    save(
      command,
      index === 'new' ? [...keys, binding] : keys.map((k, i) => (i === index ? binding : k)),
    );
    setRecording(undefined);
    setError(undefined);
  };

  // キーを待っているあいだは、どこにフォーカスがあってもキーを拾う（ボタンの Space や Enter も）
  useEffect(() => {
    if (!recording) return;
    const onKey = (e: KeyboardEvent) => {
      if (e.isComposing) return;
      e.preventDefault();
      e.stopPropagation();
      if (e.repeat) return;
      if (e.key === 'Escape') {
        setRecording(undefined);
        setError(undefined);
        return;
      }
      const binding = bindingFromEvent(e);
      if (binding) assign(recording, binding);
    };
    window.addEventListener('keydown', onKey, true);
    return () => window.removeEventListener('keydown', onKey, true);
  });

  const start = (next: Recording) => {
    setRecording(next);
    setError(undefined);
  };

  return (
    <SettingsPage title={t('keyboard.title')}>
      {GROUPS.map((group) => (
        <SettingsPanel key={group.title} title={t(group.title)}>
          <ul className="m-0 flex list-none flex-col divide-y p-0">
            {group.commands.map((command) => (
              <CommandRow
                key={command}
                command={command}
                hideScope={group.hideScope}
                bindings={bindings}
                changed={overrides[command] !== undefined}
                recording={recording?.command === command ? recording.index : undefined}
                error={error?.command === command ? error.message : undefined}
                onRecord={(index) => start({ command, index })}
                onRemove={(index) =>
                  save(
                    command,
                    bindings[command].filter((_, i) => i !== index),
                  )
                }
                onReset={() => {
                  shortcutSetting.set(withBindings(overrides, command, shortcutDef(command).keys));
                  if (recording?.command === command) setRecording(undefined);
                  if (error?.command === command) setError(undefined);
                }}
              />
            ))}
          </ul>
        </SettingsPanel>
      ))}
      <p className="muted m-0 text-sm">{t('keyboard.datacast')}</p>
      <div>
        <Button
          variant="outline"
          disabled={Object.keys(overrides).length === 0}
          onClick={() => {
            shortcutSetting.set({});
            setRecording(undefined);
            setError(undefined);
          }}
        >
          <RotateCcw aria-hidden />
          {t('keyboard.resetAll')}
        </Button>
      </div>
    </SettingsPage>
  );
};

const CommandRow = ({
  command,
  hideScope,
  bindings,
  changed,
  recording,
  error,
  onRecord,
  onRemove,
  onReset,
}: {
  command: ShortcutCommand;
  hideScope?: boolean;
  bindings: ShortcutBindings;
  changed: boolean;
  /** キーを待っている位置 */
  recording: number | 'new' | undefined;
  error: string | undefined;
  onRecord: (index: number | 'new') => void;
  onRemove: (index: number) => void;
  onReset: () => void;
}) => {
  const def = shortcutDef(command);
  const keys = bindings[command];
  return (
    <li className="flex flex-col gap-2 py-3 first:pt-0 last:pb-0 sm:flex-row sm:items-start">
      <div className="min-w-0 flex-1">
        <p className="m-0 text-sm font-medium">{t(def.label)}</p>
        {!hideScope && (
          <p className="muted m-0 text-xs">
            {def.scopes.map((s) => t(`keyboard.scope.${s}`)).join(' / ')}
          </p>
        )}
      </div>
      <div className="flex flex-col gap-1 sm:items-end">
        <div className="flex flex-wrap items-center gap-1.5">
          {keys.length === 0 && recording === undefined && (
            <span className="muted text-sm">{t('keyboard.none')}</span>
          )}
          {keys.map((key, index) => (
            <span
              key={key}
              className={cn(
                'inline-flex items-center rounded-md border bg-muted/50',
                recording === index && 'border-primary ring-2 ring-primary/30',
              )}
            >
              <button
                type="button"
                className="flex items-center gap-0.5 border-0 bg-transparent py-1 pr-1 pl-2"
                aria-label={t('keyboard.change', { key: bindingLabel(key) })}
                title={t('keyboard.change', { key: bindingLabel(key) })}
                onClick={() => onRecord(index)}
              >
                <KeyCaps binding={key} />
              </button>
              <button
                type="button"
                className="grid size-6 place-items-center rounded border-0 bg-transparent p-0 text-muted-foreground hover:text-foreground"
                aria-label={t('keyboard.remove', { key: bindingLabel(key) })}
                title={t('keyboard.remove', { key: bindingLabel(key) })}
                onClick={() => onRemove(index)}
              >
                <X className="size-3.5" aria-hidden />
              </button>
            </span>
          ))}
          {recording === 'new' && (
            <span className="rounded-md border border-dashed border-primary px-2 py-1 text-sm">
              …
            </span>
          )}
          {keys.length < MAX_KEYS_PER_COMMAND && recording !== 'new' && (
            <Button
              variant="ghost"
              size="icon-sm"
              aria-label={t('keyboard.add')}
              title={t('keyboard.add')}
              onClick={() => onRecord('new')}
            >
              <Plus aria-hidden />
            </Button>
          )}
          {changed && (
            <Button
              variant="ghost"
              size="icon-sm"
              aria-label={t('keyboard.reset')}
              title={t('keyboard.reset')}
              onClick={onReset}
            >
              <RotateCcw aria-hidden />
            </Button>
          )}
        </div>
        {recording !== undefined && (
          <p role="status" className="m-0 text-xs text-primary">
            {t('keyboard.recording')}
          </p>
        )}
        {error && (
          <p role="alert" className="error m-0 text-xs">
            {error}
          </p>
        )}
      </div>
    </li>
  );
};

/** キーをキーキャップの形で出す */
const KeyCaps = ({ binding }: { binding: string }) => (
  <>
    {bindingParts(binding).map((part, i) => (
      <kbd
        // biome-ignore lint/suspicious/noArrayIndexKey: 同じキーの中の並びは変わらない
        key={i}
        className="rounded border border-b-2 bg-background px-1.5 font-mono text-xs leading-5"
      >
        {part}
      </kbd>
    ))}
  </>
);
