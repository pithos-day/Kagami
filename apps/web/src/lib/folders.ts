/** 録画のフォルダの判定（server の store/folder.go と同じ決まり） */

import { t } from '../i18n/index.ts';

/** フォルダの名前の長さの上限（文字数） */
export const FOLDER_NAME_MAX = 64;

type NamedFolder = { id: string; name: string };

/** 名前の長さは server と同じく文字（コードポイント）で数える */
const nameLength = (name: string) => [...name].length;

/**
 * フォルダの名前を使えない理由。使えるなら undefined。
 * 同じ名前（大文字と小文字は区別しない）のフォルダがあれば断る。selfId のフォルダ（名前を変えるとき）は除く
 */
export const folderNameError = (
  name: string,
  folders: readonly NamedFolder[],
  selfId?: string,
): string | undefined => {
  const trimmed = name.trim();
  if (trimmed === '') return t('folder.problem.empty');
  if (nameLength(trimmed) > FOLDER_NAME_MAX)
    return t('folder.problem.long', { max: FOLDER_NAME_MAX });
  if (/[\t\n\r]/.test(trimmed)) return t('folder.problem.newline');
  const lower = trimmed.toLowerCase();
  if (folders.some((f) => f.id !== selfId && f.name.toLowerCase() === lower))
    return t('folder.problem.taken');
  return undefined;
};

/**
 * ルールの録画を入れるフォルダの名前。名前を入れていなければキーワードを使う（長すぎれば切る）。
 * どちらもなければ undefined
 */
export const ruleFolderName = (name: string, keyword: string): string | undefined => {
  const explicit = name.trim();
  if (explicit !== '') return explicit;
  const fallback = [...keyword.trim()].slice(0, FOLDER_NAME_MAX).join('').trim();
  return fallback === '' ? undefined : fallback;
};

/** ルールのフォルダの指定を保存できない理由。指定しないとき・保存できるときは undefined */
export const ruleFolderError = (
  folder: { enabled: boolean; name: string },
  keyword: string,
): string | undefined => {
  if (!folder.enabled) return undefined;
  if (ruleFolderName(folder.name, keyword) === undefined) return t('folder.problem.noKeyword');
  const explicit = folder.name.trim();
  if (explicit === '') return undefined;
  if (nameLength(explicit) > FOLDER_NAME_MAX)
    return t('folder.problem.long', { max: FOLDER_NAME_MAX });
  if (/[\t\n\r]/.test(explicit)) return t('folder.problem.newline');
  return undefined;
};

/** フォルダ ID → 入っている録画の数 */
export const folderCounts = (recorded: Record<string, string>): Map<string, number> => {
  const counts = new Map<string, number>();
  for (const folder of Object.values(recorded)) counts.set(folder, (counts.get(folder) ?? 0) + 1);
  return counts;
};

/**
 * フォルダに入っている録画の ID を新しい順（ID の大きい順）に並べ、page ページ目の分を返す。
 * 録画 ID は録画を始めた順に増えるので、ID の順をおおよその新しい順として使う
 */
export const folderPageIds = (
  recorded: Record<string, string>,
  folderId: string,
  page: number,
  pageSize: number,
): { ids: number[]; total: number } => {
  const all = Object.entries(recorded)
    .filter(([, folder]) => folder === folderId)
    .map(([id]) => Number(id))
    .sort((a, b) => b - a);
  return { ids: all.slice(page * pageSize, (page + 1) * pageSize), total: all.length };
};
