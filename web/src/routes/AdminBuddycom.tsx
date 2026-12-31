import { Upload } from 'lucide-react';
import { useMemo, useRef, useState } from 'react';
import { Link, useLoaderData, useRevalidator } from 'react-router';
import {
  buddycomApi,
  type BuddycomPreview,
  type BuddycomState,
  type BuddycomStatus,
  type CsvError,
  type Department,
} from '../api';
import { BuddycomTabs } from '@/components/BuddycomTabs';
import { SecretRow } from '@/components/BuddycomCard';
import { ErrorAlert, Notice, Page, PageHeader, Section, Stat } from '@/components/Page';
import {
  Badge,
  Button,
  Card,
  CardContent,
  CardHeader,
  CardTitle,
  Input,
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
  Sheet,
  SheetContent,
  SheetDescription,
  SheetHeader,
  SheetTitle,
  Table,
  TableBody,
  TableCell,
  TableHead,
  TableHeader,
  TableRow,
  Label,
} from '@kosensai/ui';
import { mdhm } from '@/lib/datetime';
import { useAction } from '@/lib/useAction';
import { useQueryParam } from '@/lib/useQueryParam';
import { TEXTS } from '@/lib/texts';

const T = TEXTS.adminBuddycom;

export type AdminBuddycomData = {
  status: BuddycomStatus;
  departments: Department[];
};

const STATE: Record<
  BuddycomState,
  { label: string; variant: 'default' | 'secondary' | 'outline' }
> = {
  none: { label: TEXTS.adminBuddycom.unregistered, variant: 'outline' },
  unviewed: { label: T.stateUnviewed, variant: 'secondary' },
  viewed: { label: TEXTS.adminBuddycom.shown, variant: 'default' },
};

function RevealSheet({
  user,
  onClose,
}: {
  user: BuddycomStatus['users'][number] | null;
  onClose: () => void;
}) {
  const [secret, setSecret] = useState<{ loginId: string; password: string } | null>(null);
  const { run, pending, error } = useAction();
  return (
    <Sheet open={!!user} onOpenChange={(o) => !o && onClose()}>
      <SheetContent side="bottom" className="max-h-[85vh] gap-4 p-4">
        <SheetHeader className="p-0">
          <SheetTitle>{user?.name}</SheetTitle>
          <SheetDescription>{user ? STATE[user.state].label : ''}</SheetDescription>
        </SheetHeader>
        {user && (
          <div className="space-y-4 pb-2" key={user.userId}>
            {secret ? (
              <>
                <SecretRow label={TEXTS.buddycomCard.loginId} value={secret.loginId} />
                <SecretRow
                  label={TEXTS.buddycomCard.initialPassword}
                  value={secret.password}
                  secret
                />
              </>
            ) : (
              <Button
                className="h-11 w-full"
                disabled={pending}
                onClick={() =>
                  void run(() => buddycomApi.reveal(user.userId), { onSuccess: setSecret })
                }
              >
                {TEXTS.common.show}
              </Button>
            )}
            {error && <ErrorAlert>{error}</ErrorAlert>}
          </div>
        )}
      </SheetContent>
    </Sheet>
  );
}

/** CSV を使わず、1人分のパスワードを登録・上書きする。ログインIDは学籍番号から決まる */
function SaveSheet({
  user,
  onClose,
}: {
  user: BuddycomStatus['users'][number] | null;
  onClose: () => void;
}) {
  const [loginId, setLoginId] = useState('');
  const [password, setPassword] = useState('');
  const { run, pending, error } = useAction();
  const { revalidate } = useRevalidator();
  const close = () => {
    setLoginId('');
    setPassword('');
    onClose();
  };
  return (
    <Sheet open={!!user} onOpenChange={(o) => !o && close()}>
      <SheetContent side="bottom" className="max-h-[85vh] gap-4 p-4">
        <SheetHeader className="p-0">
          <SheetTitle>{user?.name}</SheetTitle>
          <SheetDescription>
            {user?.state === 'none' ? TEXTS.adminBuddycom.unregistered : T.overwriteWarning}
          </SheetDescription>
        </SheetHeader>
        {user && (
          <form
            className="space-y-3 pb-2"
            key={user.userId}
            onSubmit={(e) => {
              e.preventDefault();
              void run(
                () =>
                  buddycomApi.saveAccount(user.userId, {
                    password,
                    ...(loginId.trim() !== '' && { loginId: loginId.trim() }),
                  }),
                {
                  success: T.savedToast,
                  onSuccess: () => {
                    close();
                    void revalidate();
                  },
                },
              );
            }}
          >
            <Label className="block space-y-1 text-sm">
              <span>
                {T.loginIdPrefix(
                  user.studentNo ? T.loginIdEmptyHint : user.state === 'none' ? T.requiredMark : '',
                )}
              </span>
              <Input
                aria-label={TEXTS.buddycomCard.loginId}
                placeholder={
                  user.studentNo ? `${user.studentNo}@nara-k.ac.jp` : TEXTS.buddycomCard.loginId
                }
                className="h-11"
                autoComplete="off"
                value={loginId}
                onChange={(e) => setLoginId(e.target.value)}
              />
            </Label>
            <Label className="block space-y-1 text-sm">
              <span>{TEXTS.buddycomCard.initialPassword}</span>
              <Input
                aria-label={TEXTS.buddycomCard.initialPassword}
                placeholder={TEXTS.buddycomCard.initialPassword}
                className="h-11"
                autoComplete="off"
                value={password}
                onChange={(e) => setPassword(e.target.value)}
              />
            </Label>
            {error && <ErrorAlert>{error}</ErrorAlert>}
            <Button
              type="submit"
              className="h-11 w-full"
              disabled={
                pending ||
                password.trim() === '' ||
                (!user.studentNo && user.state === 'none' && loginId.trim() === '')
              }
            >
              {TEXTS.common.register}
            </Button>
          </form>
        )}
      </SheetContent>
    </Sheet>
  );
}

// ───────── ユーザー一覧（表） ─────────

function UsersSection({
  status,
  departments,
}: {
  status: BuddycomStatus;
  departments: Department[];
}) {
  // 絞り込みは URL に持つ（詳細から戻っても、絞り込みが残る）。検索語は IME 変換中に URL を書き換えないよう、手元でも持つ
  const [qParam, setQParam] = useQueryParam('q');
  const [deptParam, setDeptParam] = useQueryParam('dept');
  const [stateParam, setStateParam] = useQueryParam('state');
  const [searchText, setSearchText] = useState(qParam ?? '');
  const q = qParam ?? '';
  const dept = deptParam ?? 'all';
  const state = stateParam ?? 'all';
  const setDept = (v: string) => setDeptParam(v === 'all' ? null : v);
  const setState = (v: string) => setStateParam(v === 'all' ? null : v);
  const [open, setOpen] = useState<BuddycomStatus['users'][number] | null>(null);
  const [editing, setEditing] = useState<BuddycomStatus['users'][number] | null>(null);
  const deptName = useMemo(() => new Map(departments.map((d) => [d.id, d.name])), [departments]);
  const rows = status.users.filter(
    (u) =>
      (state === 'all' || u.state === state) &&
      (dept === 'all' || u.departmentIds.includes(Number(dept))) &&
      (q.trim() === '' || u.name.includes(q.trim()) || (u.studentNo ?? '').includes(q.trim())),
  );
  return (
    <Section id="bc-users" title={TEXTS.common.backUsers}>
      <div className="grid gap-2 sm:grid-cols-3">
        <Input
          type="search"
          aria-label={TEXTS.adminBuddycom.searchByNameOrId}
          placeholder={T.searchPlaceholder}
          className="h-11 sm:h-9"
          value={searchText}
          onChange={(e) => {
            setSearchText(e.target.value);
            if (!(e.nativeEvent as InputEvent).isComposing) setQParam(e.target.value || null);
          }}
          onCompositionEnd={(e) => setQParam(e.currentTarget.value || null)}
        />
        <Select value={dept} onValueChange={(v) => v !== null && setDept(v)}>
          <SelectTrigger className="h-11 w-full sm:h-9" aria-label={T.filterByDept}>
            <SelectValue />
          </SelectTrigger>
          <SelectContent>
            <SelectItem value="all">{T.allDepartments}</SelectItem>
            {departments.map((d) => (
              <SelectItem key={d.id} value={String(d.id)}>
                {d.name}
              </SelectItem>
            ))}
          </SelectContent>
        </Select>
        <Select value={state} onValueChange={(v) => v !== null && setState(v)}>
          <SelectTrigger className="h-11 w-full sm:h-9" aria-label={T.filterByStatus}>
            <SelectValue />
          </SelectTrigger>
          <SelectContent>
            <SelectItem value="all">{T.allStatuses}</SelectItem>
            {(Object.keys(STATE) as BuddycomState[]).map((k) => (
              <SelectItem key={k} value={k}>
                {STATE[k].label}
              </SelectItem>
            ))}
          </SelectContent>
        </Select>
      </div>
      <p className="text-muted-foreground text-sm tabular-nums">{T.userCount(rows.length)}</p>
      <div className="rounded-lg border">
        <Table stack>
          <TableHeader>
            <TableRow>
              <TableHead>{TEXTS.common.name}</TableHead>
              <TableHead>{T.colStudentNo}</TableHead>
              <TableHead>{T.colDepartment}</TableHead>
              <TableHead>{TEXTS.common.status}</TableHead>
              <TableHead>{TEXTS.adminBuddycom.firstShown}</TableHead>
              <TableHead>
                <span className="sr-only">{T.colOperation}</span>
              </TableHead>
            </TableRow>
          </TableHeader>
          <TableBody>
            {rows.map((u) => (
              <TableRow key={u.userId}>
                <TableCell data-primary>
                  <Link to={`/admin/people/${u.userId}`} className="hover:underline">
                    {u.name}
                  </Link>
                </TableCell>
                <TableCell data-label={T.colStudentNo} className="tabular-nums">
                  {u.studentNo ?? '-'}
                </TableCell>
                <TableCell data-label={T.colDepartment} className="whitespace-normal">
                  {u.departmentIds.map((id) => deptName.get(id)).join(T.departmentSeparator) || '-'}
                </TableCell>
                <TableCell data-label={TEXTS.common.status}>
                  <Badge variant={STATE[u.state].variant}>{STATE[u.state].label}</Badge>
                </TableCell>
                <TableCell data-label={TEXTS.adminBuddycom.firstShown} className="tabular-nums">
                  {u.firstViewedAt ? mdhm(u.firstViewedAt) : '-'}
                </TableCell>
                <TableCell data-actions className="text-right">
                  {
                    <Button
                      variant="outline"
                      size="sm"
                      className="mr-2 h-11 sm:h-8"
                      aria-label={
                        u.state === 'none'
                          ? TEXTS.adminBuddycom.registerOneFor(u.name)
                          : TEXTS.adminBuddycom.overwriteOneFor(u.name)
                      }
                      onClick={() => setEditing(u)}
                    >
                      {u.state === 'none' ? TEXTS.common.register : TEXTS.adminBuddycom.overwrite}
                    </Button>
                  }
                  {u.state !== 'none' && (
                    <Button
                      variant="outline"
                      size="sm"
                      className="h-11 sm:h-8"
                      aria-label={TEXTS.adminBuddycom.loginInfoFor(u.name)}
                      onClick={() => setOpen(u)}
                    >
                      {TEXTS.common.confirm}
                    </Button>
                  )}
                </TableCell>
              </TableRow>
            ))}
          </TableBody>
        </Table>
      </div>
      <RevealSheet user={open} onClose={() => setOpen(null)} />
      <SaveSheet user={editing} onClose={() => setEditing(null)} />
    </Section>
  );
}

// ───────── CSV 取込 ─────────

function ErrorList({ errors }: { errors: CsvError[] }) {
  return (
    <Notice kind="error" title={T.errorCount(errors.length)}>
      <ul className="mt-1 space-y-0.5">
        {errors.slice(0, 20).map((e, i) => (
          <li key={i} className="tabular-nums">
            {T.errorLine(e.line, e.message)}
          </li>
        ))}
        {errors.length > 20 && <li>{T.moreErrors(errors.length - 20)}</li>}
      </ul>
    </Notice>
  );
}

function ImportSection() {
  const fileRef = useRef<HTMLInputElement>(null);
  const [csv, setCsv] = useState<string | null>(null);
  const [fileName, setFileName] = useState('');
  const [preview, setPreview] = useState<BuddycomPreview | null>(null);
  const { run, pending, error } = useAction();
  const { revalidate } = useRevalidator();

  async function pick(file: File | undefined) {
    if (!file) return;
    const text = await file.text();
    setCsv(text);
    setFileName(file.name);
    setPreview(null);
    void run(() => buddycomApi.preview(text), { onSuccess: setPreview });
  }
  function reset() {
    setCsv(null);
    setFileName('');
    setPreview(null);
    if (fileRef.current) fileRef.current.value = '';
  }
  async function doImport() {
    if (csv === null) return;
    await run(() => buddycomApi.import(csv), {
      success: T.importedToast,
      onSuccess: () => {
        reset();
        void revalidate();
      },
    });
  }
  const allErrors = preview?.errors ?? [];

  return (
    <Section id="bc-import" title={T.csvImportTitle}>
      <Input
        ref={fileRef}
        type="file"
        accept=".csv,text/csv"
        className="sr-only"
        aria-label={T.pickBuddycomCsv}
        onChange={(e) => void pick(e.target.files?.[0])}
      />
      <Button
        variant="outline"
        className="h-11 w-full sm:h-9 sm:w-auto"
        disabled={pending}
        onClick={() => fileRef.current?.click()}
      >
        <Upload aria-hidden />
        {fileName || T.pickCsv}
      </Button>
      {error && <ErrorAlert>{error}</ErrorAlert>}
      {allErrors.length > 0 && <ErrorList errors={allErrors} />}
      {preview && (
        <Card>
          <CardHeader>
            <CardTitle className="text-base">{T.importSummary}</CardTitle>
          </CardHeader>
          <CardContent className="space-y-4">
            <dl className="grid grid-cols-2 gap-3 sm:grid-cols-4">
              <Stat label={T.rowsToImport} value={preview.accounts} />
              <Stat label={T.rowsMatched} value={preview.matched} />
              <Stat label={T.rowsExcluded} value={preview.excluded} />
              <Stat label={T.rowsIgnored} value={preview.ignored} />
            </dl>
            {preview.unmatched.length > 0 && (
              <Notice kind="warning" title={T.unmatchedStudentNos(preview.unmatched.length)}>
                {preview.unmatched.map((u) => `${u.studentNo} ${u.displayName}`).join('、')}
              </Notice>
            )}
            {preview.emailMismatches.length > 0 && (
              <Notice kind="warning" title={T.mismatchedEmails(preview.emailMismatches.length)}>
                <ul>
                  {preview.emailMismatches.map((m) => (
                    <li key={m.studentNo} className="break-all">
                      {m.studentNo}: {m.csvEmail} / {m.appEmail}
                    </li>
                  ))}
                </ul>
              </Notice>
            )}
            {preview.withoutAccount.length > 0 && (
              <Notice kind="info" title={T.usersWithoutAccount(preview.withoutAccount.length)}>
                {preview.withoutAccount.map((u) => u.name).join('、')}
              </Notice>
            )}
            <div className="flex flex-col gap-2 sm:flex-row-reverse">
              <Button
                className="h-11 sm:h-9"
                disabled={pending || preview.errors.length > 0 || preview.accounts === 0}
                onClick={() => void doImport()}
              >
                {T.importButton}
              </Button>
              <Button variant="outline" className="h-11 sm:h-9" disabled={pending} onClick={reset}>
                {T.cancelButton}
              </Button>
            </div>
          </CardContent>
        </Card>
      )}
    </Section>
  );
}

export function AdminBuddycom() {
  const { status, departments } = useLoaderData<AdminBuddycomData>();
  const s = status.summary;
  return (
    <Page wide>
      <PageHeader title="Buddycom" />
      <BuddycomTabs />
      <dl className="grid grid-cols-2 gap-3 sm:grid-cols-4">
        <Stat label={T.registeredLabel} value={s.accounts} />
        <Stat label={T.rowsMatched} value={s.matched} />
        <Stat label={TEXTS.adminBuddycom.shown} value={s.viewed} />
        <Stat label={T.stateUnviewed} value={s.unviewed} />
      </dl>
      <ImportSection />
      <UsersSection status={status} departments={departments} />
    </Page>
  );
}
