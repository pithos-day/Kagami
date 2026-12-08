/**
 * EPGStation 側の queries.ts からも使う Kagami の API の query key。
 * trash.ts は queries.ts を import しているので、循環しないようにここに置く
 */

/** ゴミ箱の録画 */
export const trashKey = ['trash'] as const;

/** 録画のフォルダ */
export const foldersKey = ['folders'] as const;

/** ルールの録画を入れるフォルダの指定 */
export const ruleFoldersKey = ['ruleFolders'] as const;
