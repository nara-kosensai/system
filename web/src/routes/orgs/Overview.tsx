import { PersonAvatar } from '@/components/PersonAvatar';
import { ChevronRight } from 'lucide-react';
import { Link, useLoaderData, useRevalidator } from 'react-router';
import { useEffect, useState } from 'react';
import { useConfirm } from '@/components/ConfirmDialog';
import { DueBadge } from '@/components/InboxAnchor';
import { Empty, ErrorAlert, Notice, Page, PageHeader, Section } from '@/components/Page';
import {
  Badge,
  Button,
  Dialog,
  DialogContent,
  DialogFooter,
  DialogHeader,
  DialogTitle,
  Input,
  Label,
  StatusBadge,
} from '@kosensai/ui';
import { ProblemError } from '@/lib/auth';
import { personApi, type PersonHit } from '@/lib/documentsAdmin';
import { FormContext, type FormCtx } from '@/components/forms/FormContext';
import { FormFields, PrintFields } from '@/components/forms/FormFields';
import { asNode, fieldsOf, getIn, pruneForSend, setIn } from '@/lib/forms/schema';
import {
  fileToBase64,
  rosterActionLabel,
  rosterBlocked,
  rosterImportApi,
  type RosterRow,
} from '@/lib/rosterImport';
import { editionSettingsApi, type HeadcountRule } from '@/lib/editionSettings';
import { needsConfirm, type ParticipationMaterial } from '@/lib/materials';
import { useAction } from '@/lib/useAction';
import {
  advisorApi,
  bySubmissionOrder,
  changeParticipationStatus,
  fetchAdvisorPeople,
  kindLabel,
  needsAction,
  orgEditApi,
  orgExceptionApi,
  fetchParticipation,
  participationExtraApi,
  roleLabel,
  statusLabel,
  submissionStatusLabel,
  type AdvisorPerson,
  type OrgHead,
  type ParticipationExtra,
  type SubmissionSummary,
} from '@/lib/orgs';
import { TEXTS } from '@/lib/texts';

const T = TEXTS.orgsOverview;

export type OrgOverviewData = {
  head: OrgHead;
  submissions: SubmissionSummary[];
  /** 担当教員の名前とメール（読めない人には null） */
  advisors: AdvisorPerson[] | null;
  /** 状態を変えられるか（管理者） */
  canChangeStatus: boolean;
  /** 参加の追加の質問（定義と答え）。読めなければ null（節を出さない） */
  extra: ParticipationExtra | null;
  /** 団体から見える資料 */
  materials: ParticipationMaterial[];
};

const LIST = 'bg-card divide-y rounded-lg border';
/** 対応が要るフォームは、概要には5件まで出す（残りはフォームの画面で） */
const SHOWN = 5;

/** 団体の概要（名前・団体・年度・種類・状態・自分の役割、対応が要るフォーム、担当教員） */
export function OrgOverview() {
  const { head, submissions, advisors, extra, materials, canChangeStatus } =
    useLoaderData<OrgOverviewData>();
  const base = `/orgs/${head.id}`;
  const todo = submissions.filter(needsAction).sort(bySubmissionOrder);
  const role = head.memberships.map((m) => roleLabel(m.role)).join(T.roleSeparator);
  const shown = todo.slice(0, SHOWN);
  const unread = materials.filter(needsConfirm);

  return (
    <Page width="mid">
      <PageHeader
        title={head.name}
        badges={
          <>
            <Badge variant="secondary">{kindLabel(head.kind)}</Badge>
            <Badge variant="outline">{statusLabel(head.status)}</Badge>
          </>
        }
        note={
          [head.organizationName, head.fiscalYearName].filter(Boolean).join(T.roleSeparator) ||
          undefined
        }
        refresh
      />
      {canChangeStatus && <ReadyControl head={head} submissions={submissions} />}
      {canChangeStatus && <EditControl head={head} />}
      {canChangeStatus && <ExceptionControl head={head} />}

      <Section id="org-role" title={T.yourRoleTitle}>
        <div className="bg-card rounded-lg border px-3 py-3 text-sm">
          {head.mine ? (
            <p>
              {[role, head.advisor && T.advisorLabel].filter(Boolean).join(T.roleSeparator) || '—'}
            </p>
          ) : (
            <p className="text-muted-foreground">{T.notMemberAdminNote}</p>
          )}
        </div>
      </Section>

      <Section
        id="org-todo"
        title={T.formsNeedActionTitle}
        aside={todo.length > 0 && T.countItems(todo.length)}
      >
        {todo.length === 0 ? (
          <Empty>{T.noFormsNeedAction}</Empty>
        ) : (
          <ul className={LIST}>
            {shown.map((s) => (
              <li key={s.id}>
                <Link
                  to={`${base}/submissions/${s.requirementId}`}
                  className="hover:bg-accent/60 flex min-h-14 items-center gap-3 px-3 py-2"
                >
                  <span className="min-w-0 flex-1">
                    <span className="block truncate text-sm font-medium">
                      {s.name}
                      {s.required && (
                        <span className="text-muted-foreground ml-1 text-xs">
                          {TEXTS.common.required}
                        </span>
                      )}
                    </span>
                    <span className="mt-1 flex flex-wrap items-center gap-2">
                      <StatusBadge tone={s.status === 'returned' ? 'attention' : 'neutral'}>
                        {submissionStatusLabel(s.status)}
                      </StatusBadge>
                      {s.confirming && (
                        <StatusBadge tone="progress">{T.confirmingBadge}</StatusBadge>
                      )}
                      <DueBadge dueAt={s.dueAt} />
                    </span>
                  </span>
                  <ChevronRight className="text-muted-foreground size-4 shrink-0" aria-hidden />
                </Link>
              </li>
            ))}
          </ul>
        )}
        {submissions.length > 0 && (
          <Link to={`${base}/submissions`} className="text-primary text-sm underline">
            {T.viewAllForms(submissions.length)}
          </Link>
        )}
      </Section>

      {materials.length > 0 && (
        <Section id="org-materials" title={TEXTS.materials.title}>
          {unread.length > 0 && (
            <ul className={LIST}>
              {unread.map((m) => (
                <li key={m.id}>
                  <Link
                    to={`${base}/materials`}
                    className="hover:bg-accent/60 flex min-h-14 items-center gap-3 px-3 py-2"
                  >
                    <span className="min-w-0 flex-1 space-y-1">
                      <span className="block truncate text-sm font-medium">{m.title}</span>
                      <StatusBadge tone="attention">{TEXTS.materials.unconfirmed}</StatusBadge>
                    </span>
                    <ChevronRight className="text-muted-foreground size-4 shrink-0" aria-hidden />
                  </Link>
                </li>
              ))}
            </ul>
          )}
          <Link to={`${base}/materials`} className="text-primary text-sm underline">
            {TEXTS.materials.seeAll(materials.length)}
          </Link>
        </Section>
      )}

      {advisors !== null && (
        <Section id="org-advisors" title={T.advisorLabel}>
          {advisors.length > 0 ? (
            <ul className={LIST}>
              {advisors.map((a) => (
                <li key={a.personId} className="flex flex-wrap items-center px-3 py-2 text-sm">
                  <PersonAvatar personId={a.personId} name={a.displayName} className="mr-2" />
                  <span className="font-medium">{a.displayName}</span>
                  <span className="text-muted-foreground ml-2 break-all">{a.email}</span>
                </li>
              ))}
            </ul>
          ) : (
            <div className="bg-card rounded-lg border px-3 py-3 text-sm">{TEXTS.common.unset}</div>
          )}
          {canChangeStatus && <AdvisorControl head={head} advisors={advisors} />}
        </Section>
      )}

      {extra && <ExtraSection head={head} extra={extra} />}

      {canChangeStatus && <RosterImportSection head={head} />}
    </Page>
  );
}

/**
 * 参加の追加の質問（SPEC-10 10-FR-21）。答えを一覧で出し、書けるときは「回答する」で開く。
 * 項目がなければ節を出さない。委員会が記入する項目は、委員会の人だけ書ける（それ以外は読むだけ）。
 */
function ExtraSection({ head, extra }: { head: OrgHead; extra: ParticipationExtra }) {
  const [editing, setEditing] = useState(false);
  const schema = asNode(extra.schema);
  const ui = asNode(extra.uiSchema);
  const data = extra.data as Record<string, unknown>;
  const fields = fieldsOf(schema, ui, data);
  if (fields.length === 0) return null;
  const ctx: FormCtx = {
    data,
    editable: false,
    setAt: () => {},
    errors: {},
    marked: new Set(),
    formVersionId: '',
  };
  return (
    <Section id="org-extra" title={TEXTS.orgExtra.title}>
      <div className="bg-card rounded-lg border px-3 py-3">
        <FormContext.Provider value={ctx}>
          <PrintFields fields={fields} />
        </FormContext.Provider>
      </div>
      {extra.canEdit && (
        <div>
          <Button className="h-11 sm:h-9" onClick={() => setEditing(true)}>
            {TEXTS.orgExtra.answer}
          </Button>
        </div>
      )}
      {editing && <ExtraDialog head={head} extra={extra} onClose={() => setEditing(false)} />}
    </Section>
  );
}

/** 追加の質問に答える。送るのは見えている項目だけ（pruneForSend）。版（If-Match）は読んだ版 */
function ExtraDialog({
  head,
  extra,
  onClose,
}: {
  head: OrgHead;
  extra: ParticipationExtra;
  onClose: () => void;
}) {
  const revalidator = useRevalidator();
  const { run, pending, error } = useAction();
  const [data, setData] = useState<Record<string, unknown>>(extra.data as Record<string, unknown>);
  const [errors, setErrors] = useState<Record<string, string>>({});
  const schema = asNode(extra.schema);
  const ui = asNode(extra.uiSchema);
  const fields = fieldsOf(schema, ui, data);
  const ctx: FormCtx = {
    data,
    editable: true,
    // 委員会が記入する項目は、委員会の人だけ書ける
    reviewerEditable: extra.staffSide,
    setAt: (path, value) => setData((d) => setIn(d, path, value) as Record<string, unknown>),
    errors,
    marked: new Set(),
    formVersionId: '',
  };

  const save = () => {
    setErrors({});
    const body = pruneForSend(schema, data) as Record<string, unknown>;
    // 委員会の人は、委員会が記入する項目も書く（pruneForSend は外すので、ここで戻す）
    if (extra.staffSide)
      for (const f of fields)
        if (f.reviewerOnly && f.path.length === 1) body[String(f.path[0])] = getIn(data, f.path);
    void run(
      async () => {
        try {
          await participationExtraApi.save(head.id, extra.version, body);
        } catch (e) {
          if (e instanceof ProblemError && e.status === 412) {
            void revalidator.revalidate();
            throw new Error(TEXTS.orgExtra.stale, { cause: e });
          }
          if (e instanceof ProblemError && e.status === 422) {
            const map: Record<string, string> = {};
            for (const f of e.fields)
              map[f.pointer] =
                f.keyword === 'required' ? TEXTS.submission.enterValue : TEXTS.orgExtra.invalid;
            setErrors(map);
            throw new Error(TEXTS.submission.invalidFields, { cause: e });
          }
          throw e;
        }
      },
      {
        success: TEXTS.orgExtra.saved,
        onSuccess: () => {
          onClose();
          void revalidator.revalidate();
        },
      },
    );
  };

  return (
    <Dialog open onOpenChange={(o) => !o && onClose()}>
      <DialogContent className="max-h-[90vh] overflow-y-auto" aria-describedby={undefined}>
        <DialogHeader>
          <DialogTitle>{TEXTS.orgExtra.title}</DialogTitle>
        </DialogHeader>
        {error && <ErrorAlert>{error}</ErrorAlert>}
        <FormContext.Provider value={ctx}>
          <FormFields fields={fields} />
        </FormContext.Provider>
        <DialogFooter>
          <Button variant="outline" className="h-11 sm:h-9" onClick={onClose}>
            {TEXTS.common.cancel}
          </Button>
          <Button className="h-11 sm:h-9" disabled={pending} onClick={save}>
            {TEXTS.common.save}
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  );
}

/**
 * 出展可の判定（SPEC-10 10-FR-31）。決めるのは人で、足りないものがあれば示し、それでも進めるかを確かめる。
 */
function ReadyControl({ head, submissions }: { head: OrgHead; submissions: SubmissionSummary[] }) {
  const confirm = useConfirm();
  const revalidator = useRevalidator();
  const { run, pending, error } = useAction();
  if (head.status !== 'preparing' && head.status !== 'ready') return null;
  const reload = () => void revalidator.revalidate();

  const makeReady = async () => {
    // 足りないものがあるときだけ理由が返る（人数か、必須のフォーム）
    let shortage: ProblemError | null = null;
    const res = await run(async () => {
      try {
        await changeParticipationStatus(head.id, 'ready');
      } catch (e) {
        if (
          e instanceof ProblemError &&
          (e.problem === 'documents-pending' || e.rule?.startsWith('headcount-'))
        )
          shortage = e;
        else throw e;
      }
    });
    if (!res.ok) return;
    if (shortage) {
      const forms = submissions.filter((s) => s.required && s.status !== 'approved');
      const headcount = (shortage as ProblemError).problem !== 'documents-pending';
      const go = await confirm({
        title: T.readyConfirmTitle,
        content: (
          <ul className="list-disc space-y-1 pl-5 text-sm">
            {headcount && <li>{T.roleCountMismatch}</li>}
            {forms.map((s) => (
              <li key={s.id}>
                {s.name}（{submissionStatusLabel(s.status)}）
              </li>
            ))}
            {!headcount && forms.length === 0 && <li>{T.requiredFormNotApproved}</li>}
          </ul>
        ),
        confirmLabel: TEXTS.overview.allowExhibit,
      });
      if (!go) return;
      const forced = await run(() => changeParticipationStatus(head.id, 'ready', true));
      if (!forced.ok) return;
    }
    reload();
  };

  return (
    <Section id="org-ready" title={T.readyControlTitle}>
      {head.status === 'preparing' ? (
        <Button
          className="h-11 w-full sm:w-auto"
          disabled={pending}
          onClick={() => void makeReady()}
        >
          {TEXTS.overview.allowExhibit}
        </Button>
      ) : (
        <Button
          variant="outline"
          className="h-11 w-full sm:w-auto"
          disabled={pending}
          onClick={() =>
            void run(() => changeParticipationStatus(head.id, 'preparing'), { onSuccess: reload })
          }
        >
          {TEXTS.overview.backToPreparing}
        </Button>
      )}
      {error && <ErrorAlert>{error}</ErrorAlert>}
    </Section>
  );
}

/** 管理者の「情報の編集」（名前・場所・所管部門。版を読んでから変えるので、ほかの人の変更は 412 で止まる） */
function EditControl({ head }: { head: OrgHead }) {
  const [open, setOpen] = useState(false);
  return (
    <Section id="org-edit" title={T.editControlTitle}>
      <Button variant="outline" className="h-11 w-full sm:w-auto" onClick={() => setOpen(true)}>
        {TEXTS.common.edit}
      </Button>
      {open && <EditDialog head={head} onClose={() => setOpen(false)} />}
    </Section>
  );
}

function EditDialog({ head, onClose }: { head: OrgHead; onClose: () => void }) {
  const revalidator = useRevalidator();
  const { run, pending, error } = useAction();
  const [loaded, setLoaded] = useState<{
    version: number;
    location: string;
    ownerDepartmentId: string;
  } | null>(null);
  const [depts, setDepts] = useState<{ id: string; name: string }[]>([]);
  const [name, setName] = useState(head.name);
  const [location, setLocation] = useState('');
  const [dept, setDept] = useState('');
  const [loadError, setLoadError] = useState('');

  // 開いたときに、今の版と部門を読む（保存は読んだ版で行う）
  useEffect(() => {
    let alive = true;
    Promise.all([fetchParticipation(head.id), orgEditApi.departments(head.fiscalYearId)])
      .then(([v, d]) => {
        if (!alive) return;
        setLoaded({
          version: v.version,
          location: v.location,
          ownerDepartmentId: v.ownerDepartmentId ?? '',
        });
        setName(v.name);
        setLocation(v.location);
        setDept(v.ownerDepartmentId ?? '');
        setDepts(d);
      })
      .catch((e: unknown) => alive && setLoadError(e instanceof Error ? e.message : String(e)));
    return () => {
      alive = false;
    };
  }, [head.id, head.fiscalYearId]);

  async function save() {
    if (!loaded) return;
    // 変えた項目だけ送る（空の所管部門は「未設定」に戻す場合だけ空文字を送る）
    const body: { name?: string; location?: string; ownerDepartmentId?: string } = {};
    if (name.trim() !== head.name) body.name = name.trim();
    if (location !== loaded.location) body.location = location;
    if (dept !== loaded.ownerDepartmentId && dept) body.ownerDepartmentId = dept;
    const res = await run(() => orgEditApi.update(head.id, loaded.version, body), {
      success: T.savedToast,
    });
    if (res.ok) {
      void revalidator.revalidate();
      onClose();
    }
  }

  return (
    <Dialog open onOpenChange={(o) => !o && onClose()}>
      <DialogContent className="max-h-[90vh] overflow-y-auto" aria-describedby={undefined}>
        <DialogHeader>
          <DialogTitle>{T.editOrgInfoTitle}</DialogTitle>
        </DialogHeader>
        {loadError && <ErrorAlert>{loadError}</ErrorAlert>}
        <form
          className="grid gap-4"
          onSubmit={(e) => {
            e.preventDefault();
            void save();
          }}
        >
          <div className="grid gap-1.5">
            <Label htmlFor="edit-name">{TEXTS.common.name}</Label>
            <Input
              id="edit-name"
              required
              maxLength={100}
              value={name}
              onChange={(e) => setName(e.target.value)}
            />
          </div>
          <div className="grid gap-1.5">
            <Label htmlFor="edit-location">{T.placeLabel}</Label>
            <Input
              id="edit-location"
              maxLength={200}
              value={location}
              onChange={(e) => setLocation(e.target.value)}
            />
          </div>
          <div className="grid gap-1.5">
            <Label htmlFor="edit-dept">{T.departmentLabel}</Label>
            <select
              id="edit-dept"
              className="border-input bg-background h-11 rounded-md border px-3 text-base"
              value={dept}
              onChange={(e) => setDept(e.target.value)}
            >
              <option value="">{TEXTS.common.unset}</option>
              {depts.map((d) => (
                <option key={d.id} value={d.id}>
                  {d.name}
                </option>
              ))}
            </select>
          </div>
          {error && <ErrorAlert>{error}</ErrorAlert>}
          <DialogFooter>
            <Button type="button" variant="outline" onClick={onClose}>
              {T.cancelButton}
            </Button>
            <Button type="submit" disabled={pending || !loaded || !name.trim()}>
              {TEXTS.common.save}
            </Button>
          </DialogFooter>
        </form>
      </DialogContent>
    </Dialog>
  );
}

/** 人数の例外（10-FR-49）。準備中・出展可の団体に、人数のルールの例外を理由つきで認める */
function ExceptionControl({ head }: { head: OrgHead }) {
  const [open, setOpen] = useState(false);
  if (head.status !== 'preparing' && head.status !== 'ready') return null;
  return (
    <Section id="org-exception" title={T.exceptionTitle}>
      <Button variant="outline" className="h-11 w-full sm:w-auto" onClick={() => setOpen(true)}>
        {TEXTS.overview.allowException}
      </Button>
      {open && <ExceptionDialog head={head} onClose={() => setOpen(false)} />}
    </Section>
  );
}

/** 人数の規則の名前（headcount-<役割>-min / -max。足りない人数・多すぎる人数の決まりと同じ名前） */
const ruleNames = (rules: HeadcountRule[]): string[] =>
  rules.flatMap((r) => [
    ...(r.min > 0 ? [`headcount-${r.role}-min`] : []),
    ...(r.max > 0 ? [`headcount-${r.role}-max`] : []),
  ]);

function ExceptionDialog({ head, onClose }: { head: OrgHead; onClose: () => void }) {
  const revalidator = useRevalidator();
  const { run, pending, error } = useAction();
  const [rules, setRules] = useState<string[]>([]);
  const [rule, setRule] = useState('');
  const [reason, setReason] = useState('');
  const [loadError, setLoadError] = useState('');

  useEffect(() => {
    let alive = true;
    editionSettingsApi
      .headcountRules(head.fiscalYearId, head.kind)
      .then((r) => {
        if (!alive) return;
        const names = ruleNames(r);
        setRules(names);
        setRule(names[0] ?? '');
      })
      .catch((e: unknown) => alive && setLoadError(e instanceof Error ? e.message : String(e)));
    return () => {
      alive = false;
    };
  }, [head.fiscalYearId, head.kind]);

  async function save() {
    const res = await run(() => orgExceptionApi.grant(head.id, rule, reason.trim()), {
      success: T.exceptionGrantedToast,
    });
    if (res.ok) {
      void revalidator.revalidate();
      onClose();
    }
  }

  return (
    <Dialog open onOpenChange={(o) => !o && onClose()}>
      <DialogContent className="max-h-[90vh] overflow-y-auto" aria-describedby={undefined}>
        <DialogHeader>
          <DialogTitle>{T.grantExceptionTitle}</DialogTitle>
        </DialogHeader>
        {loadError && <ErrorAlert>{loadError}</ErrorAlert>}
        {rules.length === 0 && !loadError ? (
          <Empty>{T.noRuleForType}</Empty>
        ) : (
          <form
            className="grid gap-4"
            onSubmit={(e) => {
              e.preventDefault();
              void save();
            }}
          >
            <div className="grid gap-1.5">
              <Label htmlFor="exception-rule">{TEXTS.overview.rules}</Label>
              <select
                id="exception-rule"
                className="border-input bg-background h-11 rounded-md border px-3 text-base"
                value={rule}
                onChange={(e) => setRule(e.target.value)}
              >
                {rules.map((r) => (
                  <option key={r} value={r}>
                    {r}
                  </option>
                ))}
              </select>
            </div>
            <div className="grid gap-1.5">
              <Label htmlFor="exception-reason">{TEXTS.common.reason}</Label>
              <Input
                id="exception-reason"
                required
                maxLength={500}
                value={reason}
                onChange={(e) => setReason(e.target.value)}
              />
            </div>
            {error && <ErrorAlert>{error}</ErrorAlert>}
            <DialogFooter>
              <Button type="button" variant="outline" onClick={onClose}>
                {T.cancelButton}
              </Button>
              <Button type="submit" disabled={pending || !rule || !reason.trim()}>
                {TEXTS.overview.allow}
              </Button>
            </DialogFooter>
          </form>
        )}
      </DialogContent>
    </Dialog>
  );
}

/** 担当教員の追加と取り外し（管理者）。保存は全体の置き換え。 */
const ADVISOR_MAX = 10;

function AdvisorControl({ head, advisors }: { head: OrgHead; advisors: AdvisorPerson[] | null }) {
  const [open, setOpen] = useState(false);
  return (
    <div className="mt-2">
      <Button
        variant="outline"
        className="h-11 w-full sm:w-auto"
        disabled={advisors === null}
        onClick={() => setOpen(true)}
      >
        {TEXTS.overview.changeAdvisor}
      </Button>
      {open && <AdvisorDialog head={head} onClose={() => setOpen(false)} />}
    </div>
  );
}

function AdvisorDialog({ head, onClose }: { head: OrgHead; onClose: () => void }) {
  const revalidator = useRevalidator();
  const { run, pending, error } = useAction();
  const [list, setList] = useState<AdvisorPerson[] | null>(null);
  const [loadError, setLoadError] = useState('');
  const [q, setQ] = useState('');
  const [hits, setHits] = useState<PersonHit[]>([]);
  const [searching, setSearching] = useState(false);
  const [localError, setLocalError] = useState('');

  // 開いたときに、今の担当を読む（保存は読んだ一覧を置き換える）
  useEffect(() => {
    let alive = true;
    fetchAdvisorPeople(head.id)
      .then((v) => alive && setList(v))
      .catch((e: unknown) => alive && setLoadError(e instanceof Error ? e.message : String(e)));
    return () => {
      alive = false;
    };
  }, [head.id]);

  async function search() {
    setLocalError('');
    if (!q.trim()) return;
    setSearching(true);
    try {
      setHits(await personApi.search(q.trim()));
    } catch (e) {
      setLocalError(e instanceof Error ? e.message : String(e));
    } finally {
      setSearching(false);
    }
  }

  function add(hit: PersonHit) {
    if (!list) return;
    setLocalError('');
    if (list.some((a) => a.personId === hit.id)) return;
    if (list.length >= ADVISOR_MAX) {
      setLocalError(T.advisorMaxError(ADVISOR_MAX));
      return;
    }
    setList([...list, { personId: hit.id, displayName: hit.displayName, email: hit.email }]);
  }

  async function save() {
    if (!list) return;
    const res = await run(
      () =>
        advisorApi.set(
          head.id,
          list.map((a) => a.personId),
        ),
      {
        success: T.savedToast,
      },
    );
    if (res.ok) {
      void revalidator.revalidate();
      onClose();
    }
  }

  return (
    <Dialog open onOpenChange={(o) => !o && onClose()}>
      <DialogContent className="max-h-[90vh] overflow-y-auto" aria-describedby={undefined}>
        <DialogHeader>
          <DialogTitle>{T.advisorLabel}</DialogTitle>
        </DialogHeader>
        {loadError && <ErrorAlert>{loadError}</ErrorAlert>}
        {list === null && !loadError && (
          <p className="text-muted-foreground text-sm">{T.loadingAdvisors}</p>
        )}
        {list && (
          <form
            className="grid gap-4"
            onSubmit={(e) => {
              e.preventDefault();
              void search();
            }}
          >
            <div className="grid gap-2">
              <span className="text-sm font-medium">{T.currentAdvisors}</span>
              {list.length === 0 ? (
                <p className="text-muted-foreground text-sm">{TEXTS.common.unset}</p>
              ) : (
                <ul className={LIST}>
                  {list.map((a) => (
                    <li key={a.personId} className="flex items-center gap-2 px-3 py-2 text-sm">
                      <PersonAvatar personId={a.personId} name={a.displayName} />
                      <span className="min-w-0 flex-1">
                        <span className="font-medium">{a.displayName}</span>
                        <span className="text-muted-foreground ml-2 break-all">{a.email}</span>
                      </span>
                      <Button
                        type="button"
                        variant="ghost"
                        className="h-11 sm:h-8"
                        onClick={() => setList(list.filter((x) => x.personId !== a.personId))}
                      >
                        {TEXTS.common.remove}
                      </Button>
                    </li>
                  ))}
                </ul>
              )}
            </div>
            <div className="grid gap-2">
              <Label htmlFor="advisor-q">{T.addAdvisorSearch}</Label>
              <div className="flex gap-2">
                <Input
                  id="advisor-q"
                  maxLength={100}
                  placeholder={T.nameOrEmailPlaceholder}
                  value={q}
                  onChange={(e) => setQ(e.target.value)}
                />
                <Button type="submit" variant="outline" className="h-11" disabled={searching}>
                  {T.searchButton}
                </Button>
              </div>
              {hits.length > 0 && (
                <ul className={LIST}>
                  {hits.map((h) => (
                    <li key={h.id} className="flex items-center gap-2 px-3 py-2 text-sm">
                      <span className="min-w-0 flex-1">
                        <span className="font-medium">{h.displayName}</span>
                        <span className="text-muted-foreground ml-2 break-all">{h.email}</span>
                      </span>
                      <Button
                        type="button"
                        variant="outline"
                        className="h-11 sm:h-8"
                        disabled={list.some((a) => a.personId === h.id)}
                        onClick={() => add(h)}
                      >
                        {TEXTS.common.add}
                      </Button>
                    </li>
                  ))}
                </ul>
              )}
            </div>
            {localError && <ErrorAlert>{localError}</ErrorAlert>}
            {error && <ErrorAlert>{error}</ErrorAlert>}
          </form>
        )}
        <DialogFooter>
          <Button variant="outline" className="h-11" onClick={onClose}>
            {T.closeDialogButton}
          </Button>
          <Button className="h-11" disabled={!list || pending} onClick={() => void save()}>
            {TEXTS.common.save}
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  );
}

const errorText = (e: unknown): string => (e instanceof Error ? e.message : String(e));

/**
 * 名簿の CSV の取り込み（代表者・管理者）。
 * 先に確認して一行ずつの結果を出し、衝突や決まり違反があれば取り込めない（サーバーも何も書かない）。
 */
function RosterImportSection({ head }: { head: OrgHead }) {
  const revalidator = useRevalidator();
  const [csv, setCsv] = useState('');
  const [rows, setRows] = useState<RosterRow[] | null>(null);
  const [phase, setPhase] = useState<'idle' | 'checking' | 'applying'>('idle');
  const [done, setDone] = useState('');
  const [error, setError] = useState('');

  async function choose(file: File | null) {
    setRows(null);
    setDone('');
    setError('');
    setCsv('');
    if (!file) return;
    try {
      setCsv(await fileToBase64(file));
    } catch (e) {
      setError(errorText(e));
    }
  }

  async function check() {
    setPhase('checking');
    setDone('');
    setError('');
    try {
      const r = await rosterImportApi.preview(head.organizationId, head.fiscalYearId, csv);
      setRows(r.rows);
    } catch (e) {
      setError(errorText(e));
    } finally {
      setPhase('idle');
    }
  }

  async function apply() {
    setPhase('applying');
    setDone('');
    setError('');
    try {
      const { jobId } = await rosterImportApi.enqueue(head.organizationId, head.fiscalYearId, csv);
      // 結果が出るまで確かめる（2 秒おき、最大 30 回）
      for (let i = 0; i < 30; i++) {
        const job = await rosterImportApi.job(jobId);
        if (job.status === 'applied') {
          setDone(TEXTS.overview.imported);
          setRows(null);
          setCsv('');
          void revalidator.revalidate();
          return;
        }
        if (job.status === 'blocked' || job.status === 'failed') {
          setError(job.error || T.importFailed);
          return;
        }
        await new Promise((r) => setTimeout(r, 2000));
      }
      setDone(T.importAcceptedReload);
    } catch (e) {
      setError(errorText(e));
    } finally {
      setPhase('idle');
    }
  }

  const count = (rs: RosterRow[], a: RosterRow['action']) =>
    rs.filter((r) => r.action === a).length;
  const problems = rows ? rows.filter((r) => r.action !== 'add' && r.action !== 'unchanged') : [];

  return (
    <Section id="org-roster-import" title={T.rosterImportTitle}>
      <p className="text-muted-foreground text-sm">{T.rosterImportDescription}</p>
      <div className="bg-card grid gap-3 rounded-lg border p-3">
        <Label htmlFor="roster-file">{TEXTS.overview.csvFile}</Label>
        <input
          id="roster-file"
          type="file"
          accept=".csv,text/csv"
          className="text-sm"
          onChange={(e) => void choose(e.target.files?.[0] ?? null)}
        />
        <Button
          variant="outline"
          className="h-11 w-full sm:w-auto"
          disabled={!csv || phase !== 'idle'}
          onClick={() => void check()}
        >
          {TEXTS.overview.confirm}
        </Button>
      </div>

      {error && <ErrorAlert>{error}</ErrorAlert>}
      {done && <Notice kind="info">{done}</Notice>}

      {rows && (
        <div className="grid gap-3">
          <p className="text-sm">
            {T.rosterImportCounts(
              count(rows, 'add'),
              count(rows, 'unchanged'),
              count(rows, 'conflict'),
              count(rows, 'rule-violation'),
              count(rows, 'unknown-person'),
            )}
          </p>
          {problems.length > 0 && (
            <ul className={LIST}>
              {problems.map((r) => (
                <li key={`${r.line}-${r.email}`} className="px-3 py-2 text-sm">
                  {r.line}
                  {T.problemLinePrefix} {r.email}：{rosterActionLabel(r.action)}
                  {r.reason && <span className="text-muted-foreground ml-2">{r.reason}</span>}
                </li>
              ))}
            </ul>
          )}
          {rosterBlocked(rows) ? (
            <ErrorAlert>{T.rosterImportBlocked}</ErrorAlert>
          ) : count(rows, 'add') === 0 ? (
            <Notice kind="info">{T.rosterNothingToImport}</Notice>
          ) : (
            <Button
              className="h-11 w-full sm:w-auto"
              disabled={phase !== 'idle'}
              onClick={() => void apply()}
            >
              {TEXTS.overview.importCount(count(rows, 'add'))}
            </Button>
          )}
        </div>
      )}
    </Section>
  );
}
