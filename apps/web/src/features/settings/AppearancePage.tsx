import { Label } from '../../components/ui/label.tsx';
import { RadioGroup, RadioGroupItem } from '../../components/ui/radio-group.tsx';
import { t } from '../../i18n/index.ts';
import { type ThemeSetting, useThemeSetting } from '../../lib/theme.ts';

const THEMES = [
  ['system', 'appearance.theme.system'],
  ['light', 'appearance.theme.light'],
  ['dark', 'appearance.theme.dark'],
] as const;

/** 外観設定。いまはテーマ（ライト・ダーク）の切り替えだけ */
export const AppearancePage = () => {
  const [theme, setTheme] = useThemeSetting();
  return (
    <section className="page">
      <div className="page-header">
        <h1>{t('appearance.title')}</h1>
      </div>
      <h2 className="text-base font-bold">{t('appearance.theme')}</h2>
      <p className="muted mb-3 text-sm">{t('appearance.theme.description')}</p>
      <RadioGroup
        value={theme}
        onValueChange={(value) => setTheme(value as ThemeSetting)}
        className="w-fit"
      >
        {THEMES.map(([value, key]) => (
          <div key={value} className="flex items-center gap-2">
            <RadioGroupItem
              value={value}
              id={`theme-${value}`}
              className="border-muted-foreground/50 bg-transparent p-0"
            />
            <Label htmlFor={`theme-${value}`}>{t(key)}</Label>
          </div>
        ))}
      </RadioGroup>
    </section>
  );
};
