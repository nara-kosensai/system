import { Notice, Page, PageHeader } from '@/components/Page';
import { Button } from '@kosensai/ui';
import { ACCOUNTS_URL, MICROSOFT_SECURITY_URL, useAuthFeatures } from '@/lib/auth';
import { TEXTS } from '@/lib/texts';

const T = TEXTS.securitySettings;

/**
 * ログインとセキュリティ。パスキー・2段階認証・ログイン中の端末の管理は、ログインの機関（Kosensai ID。
 * Entra ID のときは Microsoft アカウント）の画面に移した。KOS の画面は作り直すまでの間、案内だけを出す。
 * 機関が決まるまで（features の取得中）は、案内のボタンを出さない。
 */
export function SecuritySettings() {
  const auth = useAuthFeatures();
  return (
    <Page width="mid">
      <PageHeader title={T.securityTitle} back={{ to: '/', label: TEXTS.common.backHome }} />
      {auth &&
        (auth.entra ? (
          <Notice kind="info" title={T.settingsInMicrosoftTitle}>
            <p>{T.microsoftSecurityNotice}</p>
            <Button className="mt-3" asChild>
              <a href={MICROSOFT_SECURITY_URL}>{T.openMicrosoftAccountButton}</a>
            </Button>
          </Notice>
        ) : (
          <Notice kind="info" title={T.settingsInKosensaiTitle}>
            <p>{T.kosensaiSecurityNotice}</p>
            <Button className="mt-3" asChild>
              <a href={ACCOUNTS_URL}>{T.openKosensaiButton}</a>
            </Button>
          </Notice>
        ))}
    </Page>
  );
}
