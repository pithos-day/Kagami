import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';
import { type Credentials, type Role, type User, usersKey } from './auth.ts';
import { json, request } from './request.ts';

/** ユーザーの管理（管理者だけ） */

export const useUsers = () =>
  useQuery({ queryKey: usersKey, queryFn: () => request<User[]>('/api/users') });

const useUsersMutation = <V>(fn: (vars: V) => Promise<unknown>) => {
  const client = useQueryClient();
  return useMutation({
    mutationFn: fn,
    onSettled: () => client.invalidateQueries({ queryKey: usersKey }),
  });
};

export const useCreateUser = () =>
  useUsersMutation((body: Credentials & { role: Role }) =>
    request('/api/users', json('POST', body)),
  );

export const useUpdateUser = () =>
  useUsersMutation(({ id, ...body }: { id: string; role?: Role; password?: string }) =>
    request(`/api/users/${id}`, json('PUT', body)),
  );

export const useDeleteUser = () =>
  useUsersMutation((id: string) => request(`/api/users/${id}`, { method: 'DELETE' }));
