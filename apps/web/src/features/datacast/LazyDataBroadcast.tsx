import { type ComponentProps, type ComponentType, lazy, Suspense } from 'react';
import type { DataBroadcast } from './DataBroadcast.tsx';

type Props = ComponentProps<typeof DataBroadcast>;

// web-bml とフォントは大きいので、データ放送を出すときだけ読み込む。
// 読み込めなくても映像は止めず、データ放送だけを出さない（失敗したことは LoadFailureNotice が知らせる）
const load = async (): Promise<{ default: ComponentType<Props> }> => {
  try {
    return { default: (await import('./DataBroadcast.tsx')).DataBroadcast };
  } catch {
    return { default: () => null };
  }
};
const Loaded = lazy(load);

export const LazyDataBroadcast = (props: Props) => (
  <Suspense fallback={null}>
    <Loaded {...props} />
  </Suspense>
);
