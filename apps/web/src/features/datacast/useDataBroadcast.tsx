import { lazy, Suspense, useState } from 'react';
import { type DatacastStatus, datacastDisabledReason } from './availability.ts';

// web-bml とフォントは大きいので、データ放送を出すときだけ読み込む
const DataBroadcast = lazy(() =>
  import('./DataBroadcast.tsx').then((m) => ({ default: m.DataBroadcast })),
);

const IDLE: DatacastStatus = { kind: 'idle' };

/**
 * データ放送を出すかと、受信の状態を持つ。データ放送の URL はセッションができてから分かるので、
 * 返す関数に操作部を作るときの URL を渡し、ボタンの設定と映像に重ねる層を受け取る。
 * 受信の状態はセッションと番組ごと。チャンネルや番組が変わると調べ直す
 * （データ放送のない番組では層を外すので、次の番組の PMT を受け取れない）
 */
export const useDataBroadcast = () => {
  const [open, setOpen] = useState(false);
  const [status, setStatus] = useState<{ key: string; value: DatacastStatus }>();

  /** programId は見ている番組（分からなければ undefined） */
  return (url: string | undefined, programId: number | undefined) => {
    const key = `${url}|${programId}`;
    const current = url !== undefined && status?.key === key ? status.value : IDLE;
    const disabledReason = datacastDisabledReason(url, current);
    const active = open && disabledReason === undefined && url !== undefined;
    return {
      control: { value: active, onChange: setOpen, disabledReason },
      layer: (video: HTMLVideoElement, sound: HTMLMediaElement) =>
        active && (
          <Suspense fallback={null}>
            <DataBroadcast
              key={url}
              url={url}
              video={video}
              sound={sound}
              onStatus={(value) => setStatus({ key, value })}
            />
          </Suspense>
        ),
    };
  };
};
