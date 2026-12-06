import { useQueryClient } from '@tanstack/react-query';
import { useEffect } from 'react';
import { io } from 'socket.io-client';
import { ownersKey } from '../kagami/owners.ts';
import { queryKeys } from './queries.ts';

/**
 * EPGStation の状態変更通知（socket.io の updateStatus）を受けて、予約と録画の表示を取り直す。
 * 他の端末や EPGStation 本体の画面、ルールによる自動予約での変更を反映するため。
 */
export const useEpgEvents = () => {
  const queryClient = useQueryClient();

  useEffect(() => {
    const socket = io({ path: '/socket.io' });
    socket.on('updateStatus', () => {
      void queryClient.invalidateQueries({ queryKey: queryKeys.reserves });
      void queryClient.invalidateQueries({ queryKey: queryKeys.reserveLists });
      // 予約やルールが増えたら、作成者も取り直す（server が記録するのは EPGStation が応答してから）
      void queryClient.invalidateQueries({ queryKey: ownersKey });
      void queryClient.invalidateQueries({ queryKey: queryKeys.rules });
      void queryClient.invalidateQueries({ queryKey: queryKeys.recorded });
      void queryClient.invalidateQueries({ queryKey: queryKeys.storages });
    });
    return () => {
      socket.disconnect();
    };
  }, [queryClient]);
};
