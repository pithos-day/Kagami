import type { CmSettings } from '../api/kagami/cmSettings.ts';

/** 決められる範囲。server の store.MaxCM… と同じ */
export const CM_SETTINGS_RANGE = {
  minPrograms: { min: 1, max: 20 },
  harvestParallel: { min: 0, max: 4 },
  harvestThreads: { min: 1, max: 8 },
} as const;

/** 数で決める項目 */
export type CmSettingsNumberField = keyof typeof CM_SETTINGS_RANGE;

/** 入力した文字列を、範囲の中の整数にする。空・小数・範囲の外なら undefined */
export const parseCmSetting = (field: CmSettingsNumberField, text: string): number | undefined => {
  if (!/^\d+$/.test(text.trim())) return undefined;
  const value = Number(text);
  const { min, max } = CM_SETTINGS_RANGE[field];
  return value >= min && value <= max ? value : undefined;
};

/** 入力した文字列から、保存する設定を作る。正しくない項目があれば、その項目の一覧 */
export const buildCmSettings = (
  useUnjudged: boolean,
  texts: Record<CmSettingsNumberField, string>,
): { settings: CmSettings } | { invalid: CmSettingsNumberField[] } => {
  const minPrograms = parseCmSetting('minPrograms', texts.minPrograms);
  const harvestParallel = parseCmSetting('harvestParallel', texts.harvestParallel);
  const harvestThreads = parseCmSetting('harvestThreads', texts.harvestThreads);
  if (minPrograms === undefined || harvestParallel === undefined || harvestThreads === undefined) {
    const invalid: CmSettingsNumberField[] = [];
    if (minPrograms === undefined) invalid.push('minPrograms');
    if (harvestParallel === undefined) invalid.push('harvestParallel');
    if (harvestThreads === undefined) invalid.push('harvestThreads');
    return { invalid };
  }
  return { settings: { useUnjudged, minPrograms, harvestParallel, harvestThreads } };
};
