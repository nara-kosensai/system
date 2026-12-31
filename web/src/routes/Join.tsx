import { useState, type ReactNode } from 'react';
import { useSearchParams } from 'react-router';
import {
  Button,
  Card,
  CardContent,
  CardDescription,
  CardHeader,
  CardTitle,
  Input,
  Label,
} from '@kosensai/ui';
import { ErrorAlert, Notice } from '@/components/Page';
import { ProblemError } from '@/lib/auth';
import { joinApi, type JoinLinkView } from '@/lib/inviteApi';
import { ruleMessage } from '@/lib/orgs';
import {
  AFFILIATION_LABEL,
  INVITE_CODE_LENGTH,
  ROLE_LABEL,
  checkInviteCode,
  formatDateTime,
  joinErrorText,
  joinNotice,
  normalizeCode,
} from '@/lib/invite';
import { TEXTS } from '@/lib/texts';

const T = TEXTS.join;

/** 招待コードを入力して登録する画面（公開）。コードを確かめてから、Microsoft（学校のアカウント）で登録する */
export function Join() {
  const [params] = useSearchParams();
  const [checked, setChecked] = useState<Checked | null>(null);
  return (
    <main className={MAIN}>
      {checked ? (
        <JoinConfirm view={checked.view} onBack={() => setChecked(null)}>
          <Button asChild className="w-full">
            <a href={`/api/v1/join/${encodeURIComponent(checked.code)}/login`}>
              {TEXTS.join.register}
            </a>
          </Button>
        </JoinConfirm>
      ) : (
        <CodeCard
          title={TEXTS.join.title}
          initialError={joinNotice(params.get('error'))}
          onChecked={setChecked}
        >
          <a href="/login" className="text-primary text-center text-sm underline">
            {TEXTS.common.login}
          </a>
        </CodeCard>
      )}
    </main>
  );
}

/**
 * ログインした人が招待コードを入力する画面（10-FR-77）。アカウントを作った直後（?welcome=1）にも開く。
 * 所属は足し算で、別のコードを続けて入れられる。
 */
export function EnterInviteCode() {
  const [params] = useSearchParams();
  const [checked, setChecked] = useState<Checked | null>(null);
  const [done, setDone] = useState(false);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const rule = params.get('rule');

  const apply = async (code: string) => {
    setBusy(true);
    setError(null);
    try {
      await joinApi.redeem(code);
      setDone(true);
    } catch (e) {
      setError(
        e instanceof ProblemError && e.status === 409
          ? ruleMessage(e.rule)
          : joinErrorText(e instanceof ProblemError ? e.problem : ''),
      );
    } finally {
      setBusy(false);
    }
  };
  const reset = () => {
    setChecked(null);
    setDone(false);
    setError(null);
  };

  if (done)
    return (
      <main className={MAIN}>
        <Card>
          <CardHeader>
            <CardTitle>{TEXTS.join.applied}</CardTitle>
          </CardHeader>
          <CardContent className="grid gap-3">
            <Button asChild className="w-full">
              <a href="/">{T.openKos}</a>
            </Button>
            <Button variant="outline" onClick={reset}>
              {TEXTS.join.another}
            </Button>
          </CardContent>
        </Card>
      </main>
    );
  return (
    <main className={MAIN}>
      {checked ? (
        <JoinConfirm view={checked.view} onBack={reset}>
          {error && <ErrorAlert>{error}</ErrorAlert>}
          <Button className="w-full" disabled={busy} onClick={() => void apply(checked.code)}>
            {TEXTS.join.apply}
          </Button>
        </JoinConfirm>
      ) : (
        <>
          {params.get('welcome') && <Notice kind="info" title={TEXTS.join.created} />}
          <CodeCard
            title={TEXTS.join.enter}
            initialError={rule ? ruleMessage(rule) : joinNotice(params.get('error'))}
            onChecked={setChecked}
          >
            <a href="/" className="text-primary text-center text-sm underline">
              {TEXTS.join.later}
            </a>
          </CodeCard>
        </>
      )}
    </main>
  );
}

const MAIN = 'mx-auto grid min-h-dvh max-w-lg content-center gap-4 p-4';
type Checked = { code: string; view: JoinLinkView };

/** 招待コードの入力欄。使えるコードなら、中身を onChecked に渡す */
function CodeCard({
  title,
  initialError,
  onChecked,
  children,
}: {
  title: string;
  initialError: string | null;
  onChecked: (c: Checked) => void;
  children: ReactNode;
}) {
  const [text, setText] = useState('');
  const [error, setError] = useState(initialError);
  const [busy, setBusy] = useState(false);
  const code = normalizeCode(text);

  const check = async (e: React.FormEvent) => {
    e.preventDefault();
    setBusy(true);
    setError(null);
    const r = await checkInviteCode(code);
    setBusy(false);
    if (r.view) onChecked({ code, view: r.view });
    else setError(r.error);
  };

  return (
    <Card>
      <CardHeader>
        <CardTitle>{title}</CardTitle>
        <CardDescription>{TEXTS.join.codeFrom}</CardDescription>
      </CardHeader>
      <CardContent>
        <form onSubmit={(e) => void check(e)} className="grid gap-4">
          {error && <ErrorAlert>{error}</ErrorAlert>}
          <div className="grid gap-2">
            <Label htmlFor="invite-code">{TEXTS.join.codeLabel}</Label>
            <Input
              id="invite-code"
              value={text}
              onChange={(e) => setText(e.target.value)}
              autoComplete="off"
              autoCapitalize="characters"
              spellCheck={false}
              maxLength={20}
              className="h-12 text-center font-mono text-xl tracking-widest"
            />
          </div>
          <Button type="submit" disabled={busy || code.length !== INVITE_CODE_LENGTH}>
            {TEXTS.join.check}
          </Button>
          {children}
        </form>
      </CardContent>
    </Card>
  );
}

/** 使えるコードの中身（所属・参加・期限）。children は、加わる・登録するボタン */
export function JoinConfirm({
  view,
  onBack,
  children,
}: {
  view: JoinLinkView;
  onBack: () => void;
  children: ReactNode;
}) {
  return (
    <Card>
      <CardHeader>
        <CardTitle>{T.inviteCodeDetails}</CardTitle>
      </CardHeader>
      <CardContent className="grid gap-4">
        <dl className="grid gap-2 text-sm">
          <div>
            <dt className="text-muted-foreground">{T.affiliationLabel}</dt>
            <dd>{AFFILIATION_LABEL[view.affiliation]}</dd>
          </div>
          {view.participationName && (
            <div>
              <dt className="text-muted-foreground">{T.participationLabel}</dt>
              <dd>
                {view.organizationName} {T.dotSeparator} {view.participationName}
                {view.role && `（${ROLE_LABEL[view.role] ?? view.role}）`}
              </dd>
            </div>
          )}
          <div>
            <dt className="text-muted-foreground">{T.inviteCodeExpiry}</dt>
            <dd>{formatDateTime(view.expiresAt)}</dd>
          </div>
        </dl>
        {children}
        <Button variant="outline" onClick={onBack}>
          {T.reenterCode}
        </Button>
      </CardContent>
    </Card>
  );
}

/** 登録のあとに戻る画面（created: 登録した。existing: 既にいる人に所属を足した） */
export function JoinDone() {
  const [params] = useSearchParams();
  const status = params.get('status');
  return (
    <main className="mx-auto grid min-h-dvh max-w-lg content-center gap-4 p-4">
      <Card>
        <CardHeader>
          <CardTitle>
            {status === 'created'
              ? T.registrationDone
              : status === 'existing'
                ? TEXTS.join.applied
                : T.confirmedDone}
          </CardTitle>
        </CardHeader>
        <CardContent>
          <Button asChild className="w-full">
            <a href="/">{T.openKos}</a>
          </Button>
        </CardContent>
      </Card>
    </main>
  );
}
