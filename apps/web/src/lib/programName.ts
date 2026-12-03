/** 番組名から [字] などの記号と話数を除いて、ルールのキーワードの初期値にする */
export const ruleKeyword = (name: string): string =>
  name
    .replace(/[[【(（][^\]】)）]*[\]】)）]/g, ' ')
    .replace(/[#＃♯第]\s*\d+.*$/, '')
    .replace(/\s+/g, ' ')
    .trim();
