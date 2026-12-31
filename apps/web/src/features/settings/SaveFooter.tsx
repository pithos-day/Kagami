import { Button } from '../../components/ui/button.tsx';
import { t } from '../../i18n/index.ts';

/** アプリの設定のパネルの下に置く保存ボタン。saved なら「保存しました」も出す */
export const SaveFooter = ({ saved, disabled }: { saved: boolean; disabled: boolean }) => (
  <>
    {saved && (
      <span className="mr-auto text-sm text-muted-foreground">{t('appSettings.saved')}</span>
    )}
    <Button type="submit" disabled={disabled}>
      {t('appSettings.save')}
    </Button>
  </>
);
