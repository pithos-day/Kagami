import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import { json, request } from './request.ts';

type ExperimentalSettings = { enabled: boolean };
const experimentalKey = ['experimental'] as const;

/** 試験的な機能をアプリ全体で有効にしているか（管理者が決める。一般ユーザーも読める） */
export const useExperimentalSettings = () =>
  useQuery({
    queryKey: experimentalKey,
    queryFn: () => request<ExperimentalSettings>('/api/kagami/experimental'),
  });

export const useUpdateExperimentalSettings = () => {
  const client = useQueryClient();
  return useMutation({
    mutationFn: (settings: ExperimentalSettings) =>
      request<ExperimentalSettings>('/api/kagami/experimental', json('PUT', settings)),
    onSuccess: (data) => client.setQueryData(experimentalKey, data),
  });
};
