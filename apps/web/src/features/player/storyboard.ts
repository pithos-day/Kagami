/**
 * 録画の全体を何枚かにまとめたスプライト画像（transcoder の storyboard）。
 * 再生バーにカーソルを合わせたときは、1 枚ずつ作る画像ではなく、ここから切り出して待たずに出す
 */

import { useQuery } from '@tanstack/react-query';
import { useEffect, useState } from 'react';
import { request } from '../../api/kagami/request.ts';

export type Storyboard =
  | {
      state: 'ready';
      /** 1 マスが表す秒数 */
      step: number;
      count: number;
      sheets: number;
      columns: number;
      rows: number;
      /** 1 マスの大きさ（px） */
      width: number;
      height: number;
    }
  | { state: 'pending' | 'unavailable' };

export type ReadyStoryboard = Extract<Storyboard, { state: 'ready' }>;

/** スプライト画像の 1 マス。sheetRows はその画像の行数（最後の 1 枚は使う行までしかない） */
export type StoryboardCell = {
  sheet: number;
  column: number;
  row: number;
  columns: number;
  sheetRows: number;
};

export const storyboardSheetUrl = (videoFileId: number, sheet: number) =>
  `/api/play/preview/recorded/${videoFileId}/storyboard/${sheet}`;

/** 録画の position 秒のマス */
export const storyboardCell = (board: ReadyStoryboard, position: number): StoryboardCell => {
  const index = Math.min(board.count - 1, Math.max(0, Math.floor(position / board.step)));
  const perSheet = board.columns * board.rows;
  const sheet = Math.floor(index / perSheet);
  const within = index % perSheet;
  const last = sheet === board.sheets - 1;
  return {
    sheet,
    column: within % board.columns,
    row: Math.floor(within / board.columns),
    columns: board.columns,
    sheetRows: last ? Math.ceil((board.count - sheet * perSheet) / board.columns) : board.rows,
  };
};

/** 作っている途中なら、この間隔で聞き直す */
const PENDING_INTERVAL = 5000;

/**
 * videoFileId のスプライト画像と、読み込み済みの画像の番号。
 * まだなければ transcoder が作り始めるので、できるまで聞き直す。読み込む前のマスは 1 枚ずつの画像を使う
 */
export const useStoryboard = (videoFileId: number | undefined) => {
  const { data } = useQuery({
    queryKey: ['storyboard', videoFileId],
    queryFn: () => request<Storyboard>(`/api/play/preview/recorded/${videoFileId}/storyboard`),
    enabled: videoFileId !== undefined,
    staleTime: Number.POSITIVE_INFINITY,
    refetchInterval: (query) => (query.state.data?.state === 'pending' ? PENDING_INTERVAL : false),
  });
  const board = data?.state === 'ready' ? data : undefined;
  const sheets = board?.sheets ?? 0;
  const [loaded, setLoaded] = useState<{ key: string; sheets: ReadonlySet<number> }>();
  const key = `${videoFileId}:${sheets}`;

  // できたら全部を先に読み込んでおく（1 時間の録画で 3 枚、合わせて 1MB ほど）
  useEffect(() => {
    if (videoFileId === undefined || sheets === 0) return;
    const images = Array.from({ length: sheets }, (_, n) => {
      const img = new Image();
      img.onload = () =>
        setLoaded((prev) => ({
          key,
          sheets: new Set([...(prev?.key === key ? prev.sheets : []), n]),
        }));
      img.src = storyboardSheetUrl(videoFileId, n);
      return img;
    });
    return () => {
      for (const img of images) img.onload = null;
    };
  }, [videoFileId, sheets, key]);

  if (!board || videoFileId === undefined) return undefined;
  return { videoFileId, board, loaded: loaded?.key === key ? loaded.sheets : new Set<number>() };
};
