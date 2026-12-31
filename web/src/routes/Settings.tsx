import { GradeCard } from '@/components/GradeCard';
import { Page, PageHeader } from '@/components/Page';
import { ACCOUNTS_URL, MICROSOFT_SECURITY_URL, logout, useAuthFeatures } from '@/lib/auth';
import type { MyGrade } from '@/lib/grade';
import { REVISION } from '@/lib/revision';
import { TEXTS } from '@/lib/texts';
import { Button, toast } from '@kosensai/ui';
import {
  Bell,
  BookOpen,
  ChevronRight,
  Copy,
  ExternalLink,
  KeyRound,
  LogOut,
  Monitor,
  Smartphone,
  Database,
} from 'lucide-react';
import { Link, useLoaderData } from 'react-router';
import type { Me } from '../api';
import { AccountIconCard } from './AccountIconCard';

const T = TEXTS.settings;

const ROW = 'hover:bg-accent/60 flex min-h-14 items-center gap-3 px-4 text-sm';
/** 今のリビジョン（イメージのタグ）。問い合わせのときに伝えてもらう */
function RevisionCard() {
  const copy = async () => {
    try {
      await navigator.clipboard.writeText(REVISION);
      toast.success(TEXTS.settings.revisionCopied);
    } catch {
      toast.error(TEXTS.settings.revisionCopyFailed);
    }
  };
  return (
    <section
      aria-label={TEXTS.settings.revision}
      className="bg-card flex items-center gap-3 rounded-lg border px-4 py-3"
    >
      <div className="min-w-0 flex-1 space-y-1">
        <h2 className="text-sm font-medium">{TEXTS.settings.revision}</h2>
        <p className="font-mono text-xs break-all select-all">{REVISION}</p>
      </div>
      <Button
        variant="outline"
        size="icon"
        className="size-11 shrink-0 sm:size-9"
        aria-label={TEXTS.settings.copyRevision}
        onClick={() => void copy()}
      >
        <Copy aria-hidden />
      </Button>
    </section>
  );
}

/** 設定の入口（全ワークスペースで共通）。ログインの設定は Kosensai ID（Entra ID のときは Microsoft アカウント）の画面で行う */
export function Settings() {
  // 学年は、取れなければ出さない（ほかの設定は使える）
  const { me, grade } = useLoaderData<{ me: Me; grade?: MyGrade | null }>();
  const auth = useAuthFeatures();
  return (
    <Page width="mid">
      <PageHeader title={T.settingsTitle} />
      <div className="bg-card rounded-lg border px-4 py-3">
        <p className="font-medium">{me.name}</p>
        <p className="text-muted-foreground text-sm break-all">
          {T.accountRoleEmailLabel(me.isAdmin ? T.adminRoleLabel : T.generalRoleLabel, me.email)}
        </p>
      </div>
      {auth?.entra && <AccountIconCard />}
      {grade && <GradeCard initial={grade} />}
      <ul className="bg-card divide-y rounded-lg border">
        <li>
          <Link to="/settings/notifications" className={ROW}>
            <Bell className="size-4" aria-hidden />
            <span className="flex-1">
              <span className="block">{TEXTS.common.notifications}</span>
              <span className="text-muted-foreground block text-xs">{T.notificationsLinkDetail}</span>
            </span>
            <ChevronRight className="text-muted-foreground size-4" aria-hidden />
          </Link>
        </li>
        <li>
          <Link to="/settings/push" className={ROW}>
            <Smartphone className="size-4" aria-hidden />
            <span className="flex-1">{T.pushNotificationsLink}</span>
            <ChevronRight className="text-muted-foreground size-4" aria-hidden />
          </Link>
        </li>
        {auth && (
          <li>
            <a href={auth.entra ? MICROSOFT_SECURITY_URL : ACCOUNTS_URL} className={ROW}>
              <KeyRound className="size-4" aria-hidden />
              <span className="flex-1">
                <span className="block">
                  {auth.entra ? T.securityMicrosoftLink : T.securityKosensaiLink}
                </span>
                <span className="text-muted-foreground block text-xs">{T.securityLinkDetail}</span>
              </span>
              <ExternalLink className="text-muted-foreground size-4" aria-hidden />
            </a>
          </li>
        )}
        <li>
          <a href="/manual.pdf" target="_blank" rel="noopener" className={ROW}>
            <BookOpen className="size-4" aria-hidden />
            <span className="flex-1">{T.manualPdfLink}</span>
            <ExternalLink className="text-muted-foreground size-4" aria-hidden />
          </a>
        </li>
      </ul>
      <ul className="bg-card divide-y rounded-lg border">
        <li>
          <Link to="/settings/display" className={ROW}>
            <Monitor className="size-4" aria-hidden />
            <span className="flex-1">
              <span className="block">{T.displayLink}</span>
              <span className="text-muted-foreground block text-xs">{T.displayLinkDetail}</span>
            </span>
            <ChevronRight className="text-muted-foreground size-4" aria-hidden />
          </Link>
        </li>
        <li>
          <Link to="/settings/account" className={ROW}>
            <Database className="size-4" aria-hidden />
            <span className="flex-1">
              <span className="block">{T.accountLink}</span>
              <span className="text-muted-foreground block text-xs">{T.accountLinkDetail}</span>
            </span>
            <ChevronRight className="text-muted-foreground size-4" aria-hidden />
          </Link>
        </li>
      </ul>
      <RevisionCard />
      <Button variant="outline" className="w-full sm:w-auto" onClick={() => void logout()}>
        <LogOut aria-hidden />
        {T.logoutButton}
      </Button>
    </Page>
  );
}
