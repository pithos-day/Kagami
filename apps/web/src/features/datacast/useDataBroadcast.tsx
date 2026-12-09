import { lazy, Suspense, useState } from 'react';
import { type DatacastStatus, datacastDisabledReason } from './availability.ts';
import type { Remote } from './DataBroadcast.tsx';
import { keyboardToRemote } from './remote.ts';

// web-bml とフォントは大きいので、データ放送を出すときだけ読み込む
const DataBroadcast = lazy(() =>
  import('./DataBroadcast.tsx').then((m) => ({ default: m.DataBroadcast })),
);

const IDLE: DatacastStatus = { kind: 'idle' };

/**
 * データ放送を出すかと、受信の状態を持つ。データ放送の URL はセッションができてから分かるので、
 * session に操作部を作るときの URL を渡し、ボタンの設定と映像に重ねる層を受け取る。
 * 受信の状態はセッションと番組ごと。チャンネルや番組が変わると調べ直す
 * （データ放送のない番組では層を外すので、次の番組の PMT を受け取れない）。
 * remote は、データ放送を出しているあいだのリモコン（プレイヤーの外に置く）。出していなければ undefined
 */
export const useDataBroadcast = () => {
  const [open, setOpen] = useState(false);
  const [status, setStatus] = useState<{ key: string; value: DatacastStatus }>();
  const [remote, setRemote] = useState<Remote>();

  /** programId は見ている番組（分からなければ undefined） */
  const session = (url: string | undefined, programId: number | undefined) => {
    const key = `${url}|${programId}`;
    const current = url !== undefined && status?.key === key ? status.value : IDLE;
    const disabledReason = datacastDisabledReason(url, current);
    const active = open && disabledReason === undefined && url !== undefined;
    return {
      control: {
        value: active,
        onChange: setOpen,
        disabledReason,
        /**
         * プレイヤーで押したキーを、データ放送が見えていれば渡す。渡したら true
         * - onButton: ボタンにフォーカスがある（Enter はそのボタンを押すのに使う）
         */
        onKey: (key: string, onButton: boolean) => {
          if (!active || !remote) return false;
          const remoteKey = keyboardToRemote(key, onButton, remote);
          if (remoteKey === undefined) return false;
          remote.press(remoteKey);
          return true;
        },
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
    };
  };

  return { session, remote };
};
