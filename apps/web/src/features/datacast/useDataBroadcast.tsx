import { lazy, Suspense, useState } from 'react';
import { createPortal } from 'react-dom';
import { useShortcutBindings } from '../../lib/shortcutSetting.ts';
import type { KeyInput } from '../../lib/shortcuts.ts';
import { type DatacastStatus, datacastDisabledReason } from './availability.ts';
import type { Remote } from './DataBroadcast.tsx';
import { DataRemote } from './DataRemote.tsx';
import { keyboardToRemote } from './remote.ts';

// web-bml とフォントは大きいので、データ放送を出すときだけ読み込む
const DataBroadcast = lazy(() =>
  import('./DataBroadcast.tsx').then((m) => ({ default: m.DataBroadcast })),
);

const IDLE: DatacastStatus = { kind: 'idle' };

/**
 * データ放送を出すかと、受信の状態を持つ。データ放送の URL はセッションができてから分かるので、
 * session に操作部を作るときの URL を渡し、映像に重ねる層とリモコンを受け取る。
 * 受信の状態はセッションと番組ごと。チャンネルや番組が変わると調べ直す
 * （データ放送のない番組では層を外すので、次の番組の PMT を受け取れない）。
 * データ放送の出し入れはリモコンの d ボタンで行う（プレイヤーの操作部には置かない）
 */
export const useDataBroadcast = () => {
  const [open, setOpen] = useState(false);
  const [status, setStatus] = useState<{ key: string; value: DatacastStatus }>();
  const [remote, setRemote] = useState<Remote>();
  const bindings = useShortcutBindings();

  /** programId は見ている番組（分からなければ undefined） */
  const session = (url: string | undefined, programId: number | undefined) => {
    const key = `${url}|${programId}`;
    const current = url !== undefined && status?.key === key ? status.value : IDLE;
    const disabledReason = datacastDisabledReason(url, current);
    const active = open && disabledReason === undefined && url !== undefined;
    const activeRemote = active ? remote : undefined;
    return {
      /**
       * プレイヤーで押したキーを、データ放送が見えていれば渡す。渡したら true
       * - onButton: ボタンにフォーカスがある（Enter と Space はそのボタンを押すのに使う）
       */
      onKey: (e: KeyInput & { repeat?: boolean }, onButton: boolean) => {
        if (!activeRemote) return false;
        const remoteKey = keyboardToRemote(e, onButton, activeRemote, bindings);
        if (remoteKey === undefined) return false;
        activeRemote.press(remoteKey);
        return true;
      },
      layer: (video: HTMLVideoElement, sound: HTMLMediaElement) =>
        active && (
          <Suspense fallback={null}>
            <DataBroadcast
              key={url}
              url={url}
              video={video}
              sound={sound}
              onStatus={(value) => setStatus({ key, value })}
              onRemote={setRemote}
            />
          </Suspense>
        ),
      /** リモコンを slot（プレイヤーの外）に置く */
      remote: (slot: HTMLElement | null) =>
        slot &&
        createPortal(
          <DataRemote
            remote={activeRemote}
            disabledReason={disabledReason}
            onOpenChange={setOpen}
          />,
          slot,
        ),
    };
  };

  return session;
};
