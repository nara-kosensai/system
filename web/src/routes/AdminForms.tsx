import { useEffect, useState } from 'react';
import { Link, useLoaderData, useNavigate, useSearchParams } from 'react-router';
import {
  Button,
  Dialog,
  DialogContent,
  DialogDescription,
  DialogHeader,
  DialogTitle,
  Input,
  Label,
  StatusBadge,
  Table,
  TableBody,
  TableCell,
  TableHead,
  TableHeader,
  TableRow,
} from '@kosensai/ui';
import { EditionSelect } from '@/components/EditionSelect';
import { Empty, ErrorAlert, Page, PageHeader } from '@/components/Page';
import { fmtDateTime } from '@/lib/datetime';
import {
  SCOPE_LABELS,
  previousYearOf,
  requirementApi,
  shiftDaysBetween,
  targetsLabel,
  type AdminFiscalYear,
  type Requirement,
} from '@/lib/documentsAdmin';
import { useAction } from '@/lib/useAction';
import { TEXTS } from '@/lib/texts';

const T = TEXTS.adminForms;

export type AdminFormsData = {
  years: AdminFiscalYear[];
  edition: AdminFiscalYear | null;
  requirements: Requirement[];
};

/** フォームの一覧（SPEC-11 11-FR-10・12・13）。年度を選び、作る・前の年度から複製する・開く・集計を見る */
export function AdminForms() {
  const { years, edition, requirements } = useLoaderData<AdminFormsData>();
  const [, setParams] = useSearchParams();
  const [copying, setCopying] = useState(false);

  if (!edition) {
    return (
      <Page wide>
        <PageHeader title={T.formsTitle} />
        <Empty>
          {T.noEdition}
          <Link to="/admin/editions" className="underline">
            {T.createEdition}
          </Link>
        </Empty>
      </Page>
    );
  }
  const query = `?edition=${edition.id}`;

  return (
    <Page wide>
      <PageHeader
        title={T.formsTitle}
        intro={T.formsIntro}
        actions={
          <>
            <Button asChild variant="outline">
              <Link to={`/admin/forms/roles${query}`}>{T.reviewRolesLink}</Link>
            </Button>
            <Button asChild>
              <Link to={`/admin/forms/new${query}`}>{TEXTS.common.create}</Link>
            </Button>
          </>
        }
      />
      <div className="flex flex-col gap-3 sm:flex-row sm:items-center">
        <EditionSelect
          years={years}
          value={edition.id}
          onChange={(id) => setParams({ edition: id })}
        />
        <Button variant="outline" onClick={() => setCopying(true)}>
          {TEXTS.adminForms.duplicateFromPrev}
        </Button>
      </div>

      {requirements.length === 0 ? (
        <Empty>{TEXTS.adminForms.noForms}</Empty>
      ) : (
        <div className="bg-card rounded-lg border">
          <Table stack>
            <TableHeader>
              <TableRow>
                <TableHead>{TEXTS.common.name}</TableHead>
                <TableHead>{T.targetColumn}</TableHead>
                <TableHead>{T.answerUnit}</TableHead>
                <TableHead>{T.receptionStart}</TableHead>
                <TableHead>{T.deadlineColumn}</TableHead>
                <TableHead>{TEXTS.common.status}</TableHead>
                <TableHead />
              </TableRow>
            </TableHeader>
            <TableBody>
              {requirements.map((r) => (
                <TableRow key={r.id}>
                  <TableCell data-primary>
                    {r.name}
                    {!r.required && (
                      <span className="text-muted-foreground ml-2 text-xs">{T.optionalLabel}</span>
                    )}
                  </TableCell>
                  <TableCell data-label={T.targetColumn}>
                    {targetsLabel(r.targetKinds, r.targetConditions)}
                  </TableCell>
                  <TableCell data-label={T.answerUnit}>
                    {SCOPE_LABELS[r.respondentScope ?? 'participation']}
                  </TableCell>
                  <TableCell data-label={T.receptionStart}>
                    {fmtDateTime(r.opensAt, TEXTS.common.unset)}
                  </TableCell>
                  <TableCell data-label={T.deadlineColumn}>
                    {fmtDateTime(r.dueAt, TEXTS.common.unset)}
                  </TableCell>
                  <TableCell data-label={TEXTS.common.status}>
                    {r.status === 'published' ? (
                      <StatusBadge tone="success">{T.publishedStatus}</StatusBadge>
                    ) : (
                      <StatusBadge tone="pending">{T.draftStatus}</StatusBadge>
                    )}
                  </TableCell>
                  <TableCell data-actions className="text-right">
                    <div className="flex justify-end gap-2">
                      {r.status === 'published' && (
                        <Button asChild size="sm" variant="outline">
                          <Link to={`/admin/forms/${r.id}/results`}>
                            {TEXTS.adminForm.aggregate}
                          </Link>
                        </Button>
                      )}
                      <Button asChild size="sm" variant="outline">
                        <Link to={`/admin/forms/${r.id}${query}`}>{TEXTS.common.open}</Link>
                      </Button>
                    </div>
                  </TableCell>
                </TableRow>
              ))}
            </TableBody>
          </Table>
        </div>
      )}

      {copying && <CopyDialog years={years} edition={edition} onClose={() => setCopying(false)} />}
    </Page>
  );
}

/**
 * 前の年度のフォームを、この年度へ複製する（11-FR-12）。下書きで作り、審査の段も写す。
 * 日付は会期の初日の差だけずらす（入力で変えられる）。
 */
function CopyDialog({
  years,
  edition,
  onClose,
}: {
  years: AdminFiscalYear[];
  edition: AdminFiscalYear;
  onClose: () => void;
}) {
  const navigate = useNavigate();
  const { run, pending, error } = useAction();
  const prev = previousYearOf(years, edition);
  const [source, setSource] = useState<Requirement[] | null>(null);
  const [loadError, setLoadError] = useState('');
  const [shift, setShift] = useState(prev ? shiftDaysBetween(prev, edition) : 365);

  useEffect(() => {
    if (!prev) return;
    let alive = true;
    requirementApi.list(prev.id).then(
      (list) => alive && setSource(list),
      () => alive && setLoadError(T.loadPrevFormsFailed),
    );
    return () => {
      alive = false;
    };
  }, [prev]);

  return (
    <Dialog open onOpenChange={(o) => !o && onClose()}>
      <DialogContent className="max-h-[90vh] overflow-y-auto" aria-describedby={undefined}>
        <DialogHeader>
          <DialogTitle>{TEXTS.adminForms.duplicateFromPrev}</DialogTitle>
          <DialogDescription>{T.copyDialogIntro}</DialogDescription>
        </DialogHeader>
        {!prev ? (
          <p className="text-muted-foreground text-sm">{T.noPrevEdition}</p>
        ) : (
          <>
            <div className="grid gap-1.5">
              <Label htmlFor="copy-shift">{TEXTS.adminForms.shiftDays}</Label>
              <Input
                id="copy-shift"
                type="number"
                min={-730}
                max={730}
                value={shift}
                onChange={(e) => setShift(Number(e.target.value))}
                className="w-32"
              />
              <p className="text-muted-foreground text-sm">
                {T.dayOffsetHint(prev.number, edition.number)}
              </p>
            </div>
            {error && <ErrorAlert>{error}</ErrorAlert>}
            {loadError && <ErrorAlert>{loadError}</ErrorAlert>}
            {source === null && !loadError ? (
              <p className="text-muted-foreground text-sm">{T.loading}</p>
            ) : source?.length === 0 ? (
              <p className="text-muted-foreground text-sm">{T.noPrevForms}</p>
            ) : (
              <ul className="divide-y rounded-lg border">
                {source?.map((r) => (
                  <li key={r.id} className="flex items-center gap-3 p-3">
                    <span className="min-w-0 flex-1 break-words text-sm">{r.name}</span>
                    <Button
                      size="sm"
                      variant="outline"
                      disabled={pending}
                      onClick={() =>
                        void run(() => requirementApi.copy(r.id, edition.id, shift), {
                          success: T.copiedAsDraft,
                          onSuccess: ({ id }) =>
                            void navigate(`/admin/forms/${id}?edition=${edition.id}`),
                        })
                      }
                    >
                      {TEXTS.common.duplicate}
                    </Button>
                  </li>
                ))}
              </ul>
            )}
          </>
        )}
      </DialogContent>
    </Dialog>
  );
}
