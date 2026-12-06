import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import { foldersKey } from './keys.ts';
import { json, request } from './request.ts';

/** 録画をまとめるフォルダ（server の store.Folder） */
export type Folder = { id: string; name: string; createdAt: number };

type Folders = {
  /** 名前の順 */
  folders: Folder[];
  /** 録画 ID → 入っているフォルダの ID（ゴミ箱の録画は入らない） */
  recorded: Record<string, string>;
};

const ruleFoldersKey = ['ruleFolders'] as const;

export const useFolders = () =>
  useQuery({
    queryKey: foldersKey,
    queryFn: () => request<Folders>('/api/kagami/folders'),
  });

const useFolderMutation = <V, R>(fn: (vars: V) => Promise<R>) => {
  const client = useQueryClient();
  return useMutation({
    mutationFn: fn,
    onSettled: () => client.invalidateQueries({ queryKey: foldersKey }),
  });
};

/** フォルダを作る・名前を変える・消す・録画を入れる（どれも管理者だけ） */
export const useCreateFolder = () =>
  useFolderMutation((name: string) =>
    request<Folder>('/api/kagami/folders', json('POST', { name })),
  );

export const useRenameFolder = () =>
  useFolderMutation(({ id, name }: { id: string; name: string }) =>
    request<Folder>(`/api/kagami/folders/${encodeURIComponent(id)}`, json('PUT', { name })),
  );

/** フォルダを消す。中の録画は消さない */
export const useDeleteFolder = () =>
  useFolderMutation((id: string) =>
    request<void>(`/api/kagami/folders/${encodeURIComponent(id)}`, { method: 'DELETE' }),
  );

/** 録画を入れるフォルダを変える。folderId が空ならフォルダから出す */
export const useSetRecordedFolder = () =>
  useFolderMutation(({ recordedId, folderId }: { recordedId: number; folderId: string }) =>
    request<void>(`/api/kagami/recorded/${recordedId}/folder`, json('PUT', { folderId })),
  );

/** ルール ID → そのルールの録画を入れるフォルダの指定（name が空ならキーワードを名前にする） */
export const useRuleFolders = () =>
  useQuery({
    queryKey: ruleFoldersKey,
    queryFn: () => request<Record<string, { name: string }>>('/api/kagami/rule-folders'),
  });

/** ルールの録画を入れるフォルダを指定する。null なら指定を外す */
export const useSetRuleFolder = () => {
  const client = useQueryClient();
  return useMutation({
    mutationFn: ({ ruleId, name }: { ruleId: number; name: string | null }) =>
      request<void>(
        `/api/kagami/rules/${ruleId}/folder`,
        name === null ? { method: 'DELETE' } : json('PUT', { name }),
      ),
    onSettled: () => client.invalidateQueries({ queryKey: ruleFoldersKey }),
  });
};
