import { useState } from 'react';
import { ErrorAlert, Notice, Page, PageHeader } from '@/components/Page';
import { Button, Input, Label } from '@kosensai/ui';
import { ProblemError, logout } from '@/lib/auth';
import { WITHDRAW_PHRASE, settingsApi } from '@/lib/settings';
import { useAction } from '@/lib/useAction';
import { TEXTS } from '@/lib/texts';

const T = TEXTS.settingsWithdraw;

/**
 * 退会（19-FR-64）。名前・メール・ログインの手段を消し、ログインを全部止める。元に戻せない。
 * 確認の段が2つ（説明を読んで進む → 決まった言葉を打つ）。打つまでは送らない。
 */
export function SettingsWithdraw() {
  const [step, setStep] = useState<'read' | 'confirm'>('read');
  const [phrase, setPhrase] = useState('');
  const { run, pending, error } = useAction();
  const ok = phrase.trim() === WITHDRAW_PHRASE;

  const withdraw = async () => {
    const r = await run(() =>
      settingsApi.withdraw().catch((e: unknown) => {
        // 団体の代表者は退会できない。代表者を変えられるのは管理者だけ（10-FR-53）
        if (e instanceof ProblemError && e.problem === 'representative-admin-only')
          throw new Error(T.orgRepCannotWithdraw);
        throw e;
      }),
    );
    if (r.ok) await logout();
  };

  return (
    <Page width="mid">
      <PageHeader
        title={T.withdrawTitle}
        back={{ to: '/settings', label: T.withdrawBackToSettings }}
      />
      {error && <ErrorAlert>{error}</ErrorAlert>}
      <Notice kind="warning" title={T.withdrawIrreversible}>
        <ul className="list-disc space-y-1 pl-5 text-sm">
          <li>{T.withdrawRemovesAccountInfo}</li>
          <li>{T.withdrawStopsLogin}</li>
          <li>{T.withdrawKeepsRecords}</li>
        </ul>
      </Notice>
      {step === 'read' ? (
        <Button
          variant="destructive"
          className="h-11 w-full sm:w-auto"
          onClick={() => setStep('confirm')}
        >
          {T.withdrawProceedButton}
        </Button>
      ) : (
        <div className="bg-card space-y-3 rounded-lg border p-4">
          <Label htmlFor="withdraw-phrase">{T.withdrawPhraseConfirmLabel(WITHDRAW_PHRASE)}</Label>
          <Input
            id="withdraw-phrase"
            value={phrase}
            onChange={(e) => setPhrase(e.target.value)}
            autoComplete="off"
            className="h-11 text-base sm:h-9"
          />
          <div className="flex flex-col gap-2 sm:flex-row">
            <Button
              variant="destructive"
              className="h-11 sm:h-9"
              disabled={!ok || pending}
              onClick={() => void withdraw()}
            >
              {T.withdrawSubmitButton}
            </Button>
            <Button variant="outline" className="h-11 sm:h-9" onClick={() => setStep('read')}>
              {T.cancelWithdrawButton}
            </Button>
          </div>
        </div>
      )}
    </Page>
  );
}
