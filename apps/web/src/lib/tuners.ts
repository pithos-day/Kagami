/**
 * チューナーを放送波（GR・BS・CS など）ごとに数える。
 * 地上波のチューナーが空いていても BS は受信できないので、足りるかは総数ではなく、受信できるチューナーで数える
 */

/**
 * 同じ放送波を受信できるチューナーの集まり（transcoder の GET /api/play/tuners の groups）。
 * types が空なら分からないので、どの放送波も受信できるものとして数える
 */
type TunerGroup = { types: readonly string[]; total: number; free: number };

const receives = (types: readonly string[], type: string) =>
  types.length === 0 || types.includes(type);

/** チューナーの数と空き。groups がない（古い transcoder）ときは、総数だけで数える */
export type TunerCounts = { total: number; free: number; groups?: readonly TunerGroup[] };

const hasGroups = (
  tuners: TunerCounts,
): tuners is TunerCounts & { groups: readonly TunerGroup[] } =>
  tuners.groups !== undefined && tuners.groups.length > 0;

/** type の放送波を受信できるチューナーの数と空き。type が分からなければ全部のチューナー */
export const tunersFor = (
  tuners: TunerCounts,
  type: string | undefined,
): { total: number; free: number } => {
  if (type === undefined || !hasGroups(tuners)) return { total: tuners.total, free: tuners.free };
  const usable = tuners.groups.filter((g) => receives(g.types, type));
  return {
    total: usable.reduce((n, g) => n + g.total, 0),
    free: usable.reduce((n, g) => n + g.free, 0),
  };
};

/**
 * type とチューナーを取り合う放送波（type も含む）。BS と CS を両方受信できるチューナーがあれば、BS と CS は取り合う。
 * どの放送波とも取り合うかもしれないとき（type か groups が分からない）は undefined
 */
export const competingTypes = (
  tuners: TunerCounts,
  type: string | undefined,
): ReadonlySet<string> | undefined => {
  if (type === undefined || !hasGroups(tuners)) return undefined;
  // 放送波の分からないチューナーは、どの放送波とも取り合う
  if (tuners.groups.some((g) => g.types.length === 0)) return undefined;
  const types = new Set([type]);
  for (let grew = true; grew; ) {
    grew = false;
    for (const g of tuners.groups) {
      if (!g.types.some((t) => types.has(t))) continue;
      for (const t of g.types) {
        if (!types.has(t)) {
          types.add(t);
          grew = true;
        }
      }
    }
  }
  return types;
};

/**
 * 同時に受信するチャンネルの放送波（demands。分からなければ undefined で、どのチューナーでもよい）を、
 * チューナーに 1 本ずつ割り当てられるか
 */
export const tunersFit = (
  tuners: TunerCounts,
  demands: readonly (string | undefined)[],
): boolean => {
  if (!hasGroups(tuners)) return demands.length <= tuners.total;
  // チューナー 1 本ごとの、受信できる放送波
  const slots = tuners.groups.flatMap((g) => Array.from({ length: g.total }, () => g.types));
  // slot → 割り当てた demand（二部グラフの最大マッチング）
  const assigned = new Array<number | undefined>(slots.length).fill(undefined);
  const assign = (demand: number, visited: Set<number>): boolean => {
    for (const [slot, types] of slots.entries()) {
      const type = demands[demand];
      if (visited.has(slot) || (type !== undefined && !receives(types, type))) continue;
      visited.add(slot);
      const holder = assigned[slot];
      if (holder === undefined || assign(holder, visited)) {
        assigned[slot] = demand;
        return true;
      }
    }
    return false;
  };
  return demands.every((_, i) => assign(i, new Set()));
};
