import type { ReactNode } from 'react';
import { t } from '../../i18n/index.ts';
import type { AudioTrack } from './session.ts';

export type AudioSetting = { value: AudioTrack; onChange: (value: AudioTrack) => void };
export type QualitySetting = { names: string[]; value: string; onChange: (value: string) => void };

export const SettingsMenu = ({
  audio,
  quality,
  onClose,
}: {
  audio: AudioSetting | undefined;
  quality: QualitySetting | undefined;
  onClose: () => void;
}) => (
  <div className="absolute right-0 bottom-11 z-10 w-64 rounded-lg bg-black/90 p-2 text-sm shadow-lg">
    {audio && (
      <MenuGroup title={t('player.audio')}>
        {(
          [
            ['main', t('player.audio.main')],
            ['sub', t('player.audio.sub')],
          ] as const
        ).map(([value, label]) => (
          <MenuItem
            key={value}
            selected={audio.value === value}
            onClick={() => {
              audio.onChange(value);
              onClose();
            }}
          >
            {label}
          </MenuItem>
        ))}
      </MenuGroup>
    )}
    {quality && (
      <MenuGroup title={t('player.quality')}>
        {quality.names.map((name) => (
          <MenuItem
            key={name}
            selected={quality.value === name}
            onClick={() => {
              quality.onChange(name);
              onClose();
            }}
          >
            {name}
          </MenuItem>
        ))}
      </MenuGroup>
    )}
  </div>
);

const MenuGroup = ({ title, children }: { title: string; children: ReactNode }) => (
  <div className="py-1">
    <p className="m-0 px-2 pb-1 text-xs text-white/60">{title}</p>
    {children}
  </div>
);

const MenuItem = ({
  selected,
  onClick,
  children,
}: {
  selected: boolean;
  onClick: () => void;
  children: ReactNode;
}) => (
  <button
    type="button"
    aria-pressed={selected}
    className="flex w-full items-center justify-between rounded border-0 bg-transparent px-2 py-1.5 text-left text-white hover:bg-white/15"
    onClick={onClick}
  >
    {children}
    {selected && <span aria-hidden>✓</span>}
  </button>
);
