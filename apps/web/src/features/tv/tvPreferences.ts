import { useEffect, useState } from 'react';
import { putTvPreference, type Tv } from '../../api/kagami/tvs.ts';
import { tvPreferenceKeys } from '../../lib/settingDefaults.ts';
import { createStoredStore, type StoredStore } from '../../lib/storedStore.ts';
import { parseSyncDelay } from '../../lib/tvSync.ts';
import { commentAppearanceSetting } from '../jikkyo/commentStyle.ts';
import {
  autoSkipCmSetting,
  clockSetting,
  cmDetectionSetting,
  cmEffectSetting,
} from '../player/playerPrefs.ts';

/** TV の外観設定の項目 */
type TvPreferenceKey = (typeof tvPreferenceKeys)[number];

type TvPreferenceStore = {
  key: string;
  /** TV に保存した値（なければ null で既定）を入れる */
  applyRemote: (stored: string | null) => void;
  /** このブラウザでのいまの値を、保存する形の文字列にする（自分の設定を TV に写すとき） */
  current: () => string;
};

const entry = <T>(store: StoredStore<T>): TvPreferenceStore => ({
  key: store.key,
  applyRemote: store.applyRemote,
  current: () => store.serialize(store.get()),
});

/** TV の外観設定の項目と、その値を持つ設定（プレイヤーと同じもの） */
export const tvPreferenceStores: { [K in TvPreferenceKey]: TvPreferenceStore } = {
  'kagami.commentAppearance': entry(commentAppearanceSetting),
  'kagami.player.cmDetection': entry(cmDetectionSetting),
  'kagami.player.cmEffect': entry(cmEffectSetting),
  'kagami.player.autoSkipCm': entry(autoSkipCmSetting),
  'kagami.player.clock': entry(clockSetting),
};

/**
 * TV の映像の遅れ（ミリ秒）。TV にだけある外観設定で、手元に TV と同じ場面を流すときに使う（TV の外観設定の画面で読み書きする）
 */
export const syncDelaySetting = createStoredStore('kagami.tv.syncDelay', parseSyncDelay, String);

/**
 * TV の視聴用ページで、TV に保存した外観設定をプレイヤーと同じ設定に入れる（実況コメントや CM の処理はそれを読む）。
 * 保存していない項目は既定に戻す。TV はログインしないので、アカウントの設定とは同期しない
 */
export const useApplyTvPreferences = (preferences: Record<string, string> | undefined) => {
  const key = preferences && JSON.stringify(preferences);
  // biome-ignore lint/correctness/useExhaustiveDependencies: 中身（key）が変わったときだけ入れ直す
  useEffect(() => {
    if (!preferences) return;
    for (const k of tvPreferenceKeys) tvPreferenceStores[k].applyRemote(preferences[k] ?? null);
  }, [key]);
};

/**
 * リモコンから読み書きする、TV の「CM 検出」（TV の外観設定）。押した時点で表示を変え、TV に保存した値が届いたら合わせる。
 * 保存に失敗したら戻して、error に理由を入れる
 */
export const useTvCmDetection = (tv: Tv) => {
  const saved = cmDetectionSetting.parse(tv.preferences?.[cmDetectionSetting.key] ?? null);
  const [pending, setPending] = useState<boolean>();
  const [error, setError] = useState<string>();
  // biome-ignore lint/correctness/useExhaustiveDependencies: 保存した値が変わったら、待っている値を捨てる
  useEffect(() => setPending(undefined), [saved]);
  const onChange = (value: boolean) => {
    setPending(value);
    putTvPreference(tv.id, cmDetectionSetting.key, cmDetectionSetting.serialize(value)).then(
      () => setError(undefined),
      (e: unknown) => {
        setPending(undefined);
        setError(e instanceof Error ? e.message : String(e));
      },
    );
  };
  return { value: pending ?? saved, onChange, error };
};
