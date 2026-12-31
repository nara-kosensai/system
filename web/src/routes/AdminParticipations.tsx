import { useEffect, useState } from 'react';
import { Link, useLoaderData, useRevalidator, useSearchParams } from 'react-router';
import {
  Button,
  Dialog,
  DialogContent,
  DialogFooter,
  DialogHeader,
  DialogTitle,
  Input,
  Label,
  Table,
  TableBody,
  TableCell,
  TableHead,
  TableHeader,
  TableRow,
} from '@kosensai/ui';
import { EditionSelect } from '@/components/EditionSelect';
import { Empty, ErrorAlert, Page, PageHeader } from '@/components/Page';
import { useDesign } from '@/lib/design';
import { previousYearOf, type AdminFiscalYear } from '@/lib/documentsAdmin';
import {
  NEXT_STATUSES,
  PARTICIPATION_KIND_OPTIONS,
  adminStatusApi,
  needsStatusReason,
  ORG_KIND_LABELS,
  adminOrgApi,
  adminParticipationApi,
  type AdminOrganization,
  type AdminParticipation,
} from '@/lib/participationsAdmin';
import { kindLabel, rosterCsvUrl, statusLabel, type ParticipationStatus } from '@/lib/orgs';
import { useAction } from '@/lib/useAction';
import { TEXTS } from '@/lib/texts';

const T = TEXTS.adminParticipations;

export type AdminParticipationsData = {
  years: AdminFiscalYear[];
  edition: AdminFiscalYear | null;
  participations: AdminParticipation[];
  organizations: AdminOrganization[];
};

/** 管理の「団体」（SPEC-10 10-FR-20・21）。年度を選び、団体を作る・年度に登録する・一覧から概要を開く */
export function AdminParticipations() {
  const { years, edition, participations, organizations } =
    useLoaderData<AdminParticipationsData>();
  const [, setParams] = useSearchParams();
  const design = useDesign();
  const [adding, setAdding] = useState(false);
  const [copying, setCopying] = useState(false);
  const [changing, setChanging] = useState<AdminParticipation | null>(null);
  const previous = edition ? previousYearOf(years, edition) : null;

  if (!edition) {
    return (
      <Page wide>
        <PageHeader title={TEXTS.common.backOrgs} />
        <Empty>{TEXTS.common.noEdition}</Empty>
      </Page>
    );
  }

  const editionSelect = (
    <EditionSelect years={years} value={edition.id} onChange={(id) => setParams({ edition: id })} />
  );
  const table = (
    <Table stack>
      <TableHeader>
        <TableRow>
          <TableHead>{TEXTS.common.name}</TableHead>
          <TableHead>{TEXTS.common.backOrgs}</TableHead>
          <TableHead>{T.colKind}</TableHead>
          <TableHead>{TEXTS.common.status}</TableHead>
          <TableHead>{T.colManagingDept}</TableHead>
          <TableHead>{T.colMembers}</TableHead>
          <TableHead />
        </TableRow>
      </TableHeader>
      <TableBody>
        {participations.map((p) => (
          <TableRow key={p.id}>
            <TableCell data-primary>{p.name}</TableCell>
            <TableCell data-label={TEXTS.common.backOrgs}>{p.organizationName}</TableCell>
            <TableCell data-label={T.colKind}>{kindLabel(p.kind)}</TableCell>
            <TableCell data-label={TEXTS.common.status}>{statusLabel(p.status)}</TableCell>
            <TableCell data-label={T.colManagingDept}>
              {p.ownerDepartmentName || TEXTS.common.unset}
            </TableCell>
            <TableCell data-label={T.colMembers}>{T.memberCountText(p.memberCount)}</TableCell>
            <TableCell data-actions className="text-right">
              <div className="flex justify-end gap-2">
                {NEXT_STATUSES[p.status].length > 0 && (
                  <Button
                    size="sm"
                    variant="outline"
                    className="h-11 sm:h-8"
                    onClick={() => setChanging(p)}
                  >
                    {TEXTS.common.status}
                  </Button>
                )}
                <Button asChild size="sm" variant="outline" className="h-11 sm:h-8">
                  <a href={rosterCsvUrl(p.organizationId, edition.id)}>{T.rosterLink}</a>
                </Button>
                <Button asChild size="sm" variant="outline" className="h-11 sm:h-8">
                  <Link to={`/orgs/${p.id}`}>{TEXTS.common.open}</Link>
                </Button>
              </div>
            </TableCell>
          </TableRow>
        ))}
      </TableBody>
    </Table>
  );

  return (
    <Page wide>
      <PageHeader
        title={TEXTS.common.backOrgs}
        intro={T.participationsIntro}
        actions={
          <>
            {previous && (
              <Button variant="outline" onClick={() => setCopying(true)}>
                {TEXTS.adminForms.duplicateFromPrev}
              </Button>
            )}
            <Button onClick={() => setAdding(true)}>{TEXTS.common.register}</Button>
          </>
        }
      />
      {design === 'new' ? (
        // 一覧の操作（年度・件数）は、表と同じ面の上に置く（SmartHR の「よくあるテーブル」の並び）
        <div className="bg-card rounded-lg border">
          <div className="flex flex-wrap items-center justify-between gap-3 border-b p-3 sm:px-2">
            {editionSelect}
            <p className="text-sm tabular-nums">
              {T.participationCountLabel(participations.length)}
            </p>
          </div>
          {participations.length === 0 ? (
            <Empty className="m-4">{T.noParticipations}</Empty>
          ) : (
            table
          )}
        </div>
      ) : (
        <>
          {editionSelect}
          {participations.length === 0 ? (
            <Empty>{T.noParticipations}</Empty>
          ) : (
            <div className="bg-card rounded-lg border">{table}</div>
          )}
        </>
      )}

      {changing && (
        <StatusDialog
          participation={changing}
          onClose={() => setChanging(null)}
          onSaved={() => setChanging(null)}
        />
      )}
      {copying && previous && (
        <CopyDialog
          from={previous}
          to={edition}
          onClose={() => setCopying(false)}
          onSaved={() => setCopying(false)}
        />
      )}
      {adding && (
        <RegisterDialog
          edition={edition}
          organizations={organizations}
          onClose={() => setAdding(false)}
          onSaved={() => setAdding(false)}
        />
      )}
    </Page>
  );
}

/** 団体を年度に登録する。団体がなければ、その場で作る */
function RegisterDialog({
  edition,
  organizations,
  onClose,
  onSaved,
}: {
  edition: AdminFiscalYear;
  organizations: AdminOrganization[];
  onClose: () => void;
  onSaved: () => void;
}) {
  const { revalidate } = useRevalidator();
  const { run, pending, error } = useAction();
  const [orgId, setOrgId] = useState(organizations[0]?.id ?? '');
  const [newName, setNewName] = useState('');
  const [newKind, setNewKind] = useState<AdminOrganization['kind']>('class');
  const [kind, setKind] = useState<(typeof PARTICIPATION_KIND_OPTIONS)[number]['value']>('shop');
  const [name, setName] = useState('');
  const creating = orgId === '';

  async function save() {
    const res = await run(async () => {
      let organizationId = orgId;
      if (creating) {
        const made = await adminOrgApi.create({ name: newName.trim(), kind: newKind });
        organizationId = made.id;
      }
      await adminParticipationApi.create({
        organizationId,
        fiscalYearId: edition.id,
        kind,
        name: name.trim(),
      });
    });
    if (res.ok) {
      void revalidate();
      onSaved();
    }
  }

  return (
    <Dialog open onOpenChange={(o) => !o && onClose()}>
      <DialogContent className="max-h-[90vh] overflow-y-auto" aria-describedby={undefined}>
        <DialogHeader>
          <DialogTitle>{T.registerDialogTitle(edition.number)}</DialogTitle>
        </DialogHeader>
        <form
          className="grid gap-4"
          onSubmit={(e) => {
            e.preventDefault();
            void save();
          }}
        >
          <div className="grid gap-1.5">
            <Label htmlFor="org-select">{TEXTS.common.backOrgs}</Label>
            <select
              id="org-select"
              className="border-input bg-background h-11 rounded-md border px-3 text-base"
              value={orgId}
              onChange={(e) => setOrgId(e.target.value)}
            >
              {organizations.map((o) => (
                <option key={o.id} value={o.id}>
                  {o.name}（{ORG_KIND_LABELS[o.kind]}）
                </option>
              ))}
              <option value="">{T.createNewOption}</option>
            </select>
          </div>
          {creating && (
            <>
              <div className="grid gap-1.5">
                <Label htmlFor="new-org-name">{T.orgNameLabel}</Label>
                <Input
                  id="new-org-name"
                  required
                  maxLength={100}
                  value={newName}
                  onChange={(e) => setNewName(e.target.value)}
                />
              </div>
              <div className="grid gap-1.5">
                <Label htmlFor="new-org-kind">{T.orgKindLabel}</Label>
                <select
                  id="new-org-kind"
                  className="border-input bg-background h-11 rounded-md border px-3 text-base"
                  value={newKind}
                  onChange={(e) => setNewKind(e.target.value as AdminOrganization['kind'])}
                >
                  {Object.entries(ORG_KIND_LABELS).map(([v, l]) => (
                    <option key={v} value={v}>
                      {l}
                    </option>
                  ))}
                </select>
              </div>
            </>
          )}
          <div className="grid gap-1.5">
            <Label htmlFor="part-kind">{T.participationKindLabel}</Label>
            <select
              id="part-kind"
              className="border-input bg-background h-11 rounded-md border px-3 text-base"
              value={kind}
              onChange={(e) => setKind(e.target.value as typeof kind)}
            >
              {PARTICIPATION_KIND_OPTIONS.map((o) => (
                <option key={o.value} value={o.value}>
                  {o.label}
                </option>
              ))}
            </select>
          </div>
          <div className="grid gap-1.5">
            <Label htmlFor="part-name">{T.shopOrPlanName}</Label>
            <Input
              id="part-name"
              required
              maxLength={100}
              value={name}
              onChange={(e) => setName(e.target.value)}
            />
          </div>
          {error && <ErrorAlert>{error}</ErrorAlert>}
          <DialogFooter>
            <Button type="button" variant="outline" onClick={onClose}>
              {T.cancelButton}
            </Button>
            <Button type="submit" disabled={pending || (creating && !newName.trim())}>
              {TEXTS.common.register}
            </Button>
          </DialogFooter>
        </form>
      </DialogContent>
    </Dialog>
  );
}

/** 状態を変える（SPEC-10 10-FR-30・32）。選べるのは、今の状態から進める先だけ */
function StatusDialog({
  participation,
  onClose,
  onSaved,
}: {
  participation: AdminParticipation;
  onClose: () => void;
  onSaved: () => void;
}) {
  const { revalidate } = useRevalidator();
  const { run, pending, error } = useAction();
  const options = NEXT_STATUSES[participation.status];
  const [status, setStatus] = useState<ParticipationStatus>(options[0] ?? 'preparing');
  const [reason, setReason] = useState('');
  const needReason = needsStatusReason(status);

  async function save() {
    const res = await run(() =>
      adminStatusApi.change(participation.id, status, needReason ? reason.trim() : undefined),
    );
    if (res.ok) {
      void revalidate();
      onSaved();
    }
  }

  return (
    <Dialog open onOpenChange={(o) => !o && onClose()}>
      <DialogContent className="max-h-[90vh] overflow-y-auto" aria-describedby={undefined}>
        <DialogHeader>
          <DialogTitle>{T.statusDialogTitle(participation.name)}</DialogTitle>
        </DialogHeader>
        <form
          className="grid gap-4"
          onSubmit={(e) => {
            e.preventDefault();
            void save();
          }}
        >
          <div className="grid gap-1.5">
            <Label htmlFor="next-status">{TEXTS.adminParticipations.nextStatus}</Label>
            <select
              id="next-status"
              className="border-input bg-background h-11 rounded-md border px-3 text-base"
              value={status}
              onChange={(e) => setStatus(e.target.value as ParticipationStatus)}
            >
              {options.map((s) => (
                <option key={s} value={s}>
                  {statusLabel(s)}
                </option>
              ))}
            </select>
          </div>
          {needReason && (
            <div className="grid gap-1.5">
              <Label htmlFor="status-reason">{TEXTS.common.reason}</Label>
              <Input
                id="status-reason"
                required
                maxLength={500}
                value={reason}
                onChange={(e) => setReason(e.target.value)}
              />
            </div>
          )}
          {error && <ErrorAlert>{error}</ErrorAlert>}
          <DialogFooter>
            <Button type="button" variant="outline" onClick={onClose}>
              {T.cancelButton}
            </Button>
            <Button type="submit" disabled={pending || (needReason && !reason.trim())}>
              {TEXTS.adminParticipations.change}
            </Button>
          </DialogFooter>
        </form>
      </DialogContent>
    </Dialog>
  );
}

/** 前の年度の参加を、今の年度へ複製する（応募中として作る。10-FR-23） */
function CopyDialog({
  from,
  to,
  onClose,
  onSaved,
}: {
  from: AdminFiscalYear;
  to: AdminFiscalYear;
  onClose: () => void;
  onSaved: () => void;
}) {
  const { revalidate } = useRevalidator();
  const { run, pending, error } = useAction();
  const [list, setList] = useState<AdminParticipation[] | null>(null);
  const [loadError, setLoadError] = useState('');

  useEffect(() => {
    let alive = true;
    adminParticipationApi
      .listOfYear(from.id)
      .then((l) => alive && setList(l))
      .catch((e: unknown) => alive && setLoadError(e instanceof Error ? e.message : String(e)));
    return () => {
      alive = false;
    };
  }, [from.id]);

  async function copy(p: AdminParticipation) {
    const res = await run(() => adminStatusApi.copyTo(p.id, to.id), {
      success: T.copiedParticipationToast(p.name),
    });
    if (res.ok) {
      void revalidate();
      onSaved();
    }
  }

  return (
    <Dialog open onOpenChange={(o) => !o && onClose()}>
      <DialogContent className="max-h-[90vh] overflow-y-auto" aria-describedby={undefined}>
        <DialogHeader>
          <DialogTitle>{T.copyDialogTitle(from.number, to.number)}</DialogTitle>
        </DialogHeader>
        {loadError && <ErrorAlert>{loadError}</ErrorAlert>}
        {list === null && !loadError && <Empty>{T.loadingLabel}</Empty>}
        {list?.length === 0 && <Empty>{T.noParticipations}</Empty>}
        {list && list.length > 0 && (
          <ul className="divide-y rounded-md border">
            {list.map((p) => (
              <li key={p.id} className="flex items-center gap-3 px-3 py-2">
                <span className="min-w-0 flex-1">
                  <span className="block truncate text-sm font-medium">{p.name}</span>
                  <span className="text-muted-foreground block truncate text-xs">
                    {T.copyListItem(p.organizationName, kindLabel(p.kind), statusLabel(p.status))}
                  </span>
                </span>
                <Button
                  size="sm"
                  disabled={pending}
                  className="h-11 sm:h-8"
                  onClick={() => void copy(p)}
                >
                  {TEXTS.common.duplicate}
                </Button>
              </li>
            ))}
          </ul>
        )}
        {error && <ErrorAlert>{error}</ErrorAlert>}
        <DialogFooter>
          <Button type="button" variant="outline" onClick={onClose}>
            {T.closeButton}
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  );
}
