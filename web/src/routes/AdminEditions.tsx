import { useState } from 'react';
import { Link, useLoaderData, useRevalidator } from 'react-router';
import { XIcon } from 'lucide-react';
import {
  Button,
  Dialog,
  DialogContent,
  DialogFooter,
  DialogHeader,
  DialogTitle,
  IconButton,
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
import { useConfirm } from '@/components/ConfirmDialog';
import { Empty, ErrorAlert, Page, PageHeader } from '@/components/Page';
import {
  EDITION_STATUS_LABELS,
  editionApi,
  editionProblem,
  fiscalYearOf,
  type AdminFiscalYear,
} from '@/lib/documentsAdmin';
import { useAction } from '@/lib/useAction';
import { TEXTS } from '@/lib/texts';

const T = TEXTS.adminEditions;

export type AdminEditionsData = { years: AdminFiscalYear[] };

/** 「2026-12-05」を「2026/12/5」にする（時刻を持たない日付なので、時差で日がずれないように文字のまま直す） */
const ymd = (date: string) => date.split('-').map(Number).join('/');

/** 年度の一覧（SPEC-10 10-FR-01・SPEC-20 /admin/editions）。作る・変える・今の年度を決める */
export function AdminEditions() {
  const { years } = useLoaderData<AdminEditionsData>();
  const { revalidate } = useRevalidator();
  const confirm = useConfirm();
  const { run, pending, error } = useAction();
  const [editing, setEditing] = useState<AdminFiscalYear | 'new' | null>(null);

  async function makeCurrent(y: AdminFiscalYear) {
    const ok = await confirm({
      title: T.makeCurrentConfirm(y.number),
      description: T.makeCurrentNote,
      confirmLabel: TEXTS.adminEditions.switch,
    });
    if (ok)
      await run(() => editionApi.makeCurrent(y.id), {
        success: T.makeCurrentToast,
        onSuccess: () => void revalidate(),
      });
  }

  return (
    <Page wide>
      <PageHeader
        title={T.editionsTitle}
        intro={T.editionsIntro}
        back={{ to: '/admin/settings', label: TEXTS.systemSettings.title }}
        actions={<Button onClick={() => setEditing('new')}>{TEXTS.common.create}</Button>}
      />
      {error && <ErrorAlert>{error}</ErrorAlert>}
      {years.length === 0 ? (
        <Empty>{TEXTS.common.noEdition}</Empty>
      ) : (
        <div className="bg-card rounded-lg border">
          <Table stack>
            <TableHeader>
              <TableRow>
                <TableHead>{T.editionsTitle}</TableHead>
                <TableHead>{T.colPeriod}</TableHead>
                <TableHead>{T.colPrepStart}</TableHead>
                <TableHead>{TEXTS.common.status}</TableHead>
                <TableHead />
              </TableRow>
            </TableHeader>
            <TableBody>
              {years.map((y) => (
                <TableRow key={y.id}>
                  <TableCell data-primary className="whitespace-normal">
                    <span className="mr-2">{T.editionYearDisplay(y.number)}</span>
                    {y.isCurrent && (
                      <StatusBadge tone="success">{T.currentEditionBadge}</StatusBadge>
                    )}
                  </TableCell>
                  <TableCell data-label={T.colPeriod} className="whitespace-normal">
                    {y.days.map(ymd).join('、') || TEXTS.common.unset}
                  </TableCell>
                  <TableCell data-label={T.colPrepStart}>
                    {y.prepFrom ? ymd(y.prepFrom) : TEXTS.common.unset}
                  </TableCell>
                  <TableCell data-label={TEXTS.common.status}>
                    {EDITION_STATUS_LABELS[y.status]}
                  </TableCell>
                  <TableCell data-actions className="space-x-2 text-right whitespace-nowrap">
                    {!y.isCurrent && (
                      <Button
                        size="sm"
                        variant="outline"
                        disabled={pending}
                        onClick={() => void makeCurrent(y)}
                      >
                        {TEXTS.adminEditions.makeCurrent}
                      </Button>
                    )}
                    <Button size="sm" variant="outline" onClick={() => setEditing(y)}>
                      {TEXTS.common.edit}
                    </Button>
                    <Button size="sm" variant="outline" asChild>
                      <Link to={`/admin/editions/${y.id}`}>{T.detailsLink}</Link>
                    </Button>
                  </TableCell>
                </TableRow>
              ))}
            </TableBody>
          </Table>
        </div>
      )}
      {editing && (
        <EditionDialog
          year={editing === 'new' ? null : editing}
          years={years}
          onClose={() => {
            setEditing(null);
            // 作成だけ済んで切り替えに失敗したときも、一覧に出す
            void revalidate();
          }}
          onSaved={() => {
            setEditing(null);
            void revalidate();
          }}
        />
      )}
    </Page>
  );
}

/** 年度の作成と編集。西暦は、作った後は変えられない */
function EditionDialog({
  year,
  years,
  onClose,
  onSaved,
}: {
  year: AdminFiscalYear | null;
  years: AdminFiscalYear[];
  onClose: () => void;
  onSaved: () => void;
}) {
  const { run, pending, error } = useAction();
  const [number, setNumber] = useState(() =>
    year
      ? String(year.number)
      : years[0]
        ? String(Math.max(...years.map((y) => y.number)) + 1)
        : String(fiscalYearOf(new Date())),
  );
  const [days, setDays] = useState<string[]>(year?.days ?? []);
  const [pick, setPick] = useState('');
  const [prepFrom, setPrepFrom] = useState(year?.prepFrom ?? '');
  const [problem, setProblem] = useState('');
  // 今の年度がまだないときに作る年度は、そのまま今の年度にする
  const firstCurrent = !year && !years.some((y) => y.isCurrent);

  /** 日を選んだまま「追加」を押さずに保存しても、選んだ日を落とさない */
  const allDays = pick && !days.includes(pick) ? [...days, pick].sort() : days;

  function save() {
    const found = editionProblem(
      { number: Number(number), days: allDays, prepFrom },
      year ? years.filter((y) => y.id !== year.id) : years,
    );
    setProblem(found ?? '');
    if (found) return;
    const body = { days: allDays, ...(prepFrom ? { prepFrom } : {}) };
    void run(
      () =>
        year
          ? editionApi.update(year.id, body)
          : editionApi.create({ number: Number(number), ...body }, firstCurrent),
      { success: year ? T.editionSavedToast : T.editionCreatedToast, onSuccess: onSaved },
    );
  }

  return (
    <Dialog open onOpenChange={(o) => !o && onClose()}>
      <DialogContent className="max-h-[90vh] overflow-y-auto" aria-describedby={undefined}>
        <DialogHeader>
          <DialogTitle>
            {year
              ? TEXTS.adminEditions.editEdition(year.number)
              : TEXTS.adminEditions.createEdition}
          </DialogTitle>
        </DialogHeader>
        <form
          className="grid gap-4"
          onSubmit={(e) => {
            e.preventDefault();
            save();
          }}
        >
          {!year && (
            <div className="grid gap-1.5">
              <Label htmlFor="edition-number">{T.editionYearInput}</Label>
              <Input
                id="edition-number"
                type="number"
                inputMode="numeric"
                required
                min={2000}
                max={2100}
                step={1}
                value={number}
                onChange={(e) => setNumber(e.target.value)}
                className="w-32"
              />
            </div>
          )}
          <div className="grid gap-1.5">
            <Label htmlFor="edition-day">{T.periodDaysLabel}</Label>
            {days.length > 0 && (
              <ul className="flex flex-wrap gap-2">
                {days.map((d) => (
                  <li key={d} className="flex items-center rounded-md border pl-3 text-sm">
                    {ymd(d)}
                    <IconButton
                      type="button"
                      variant="ghost"
                      aria-label={TEXTS.adminEditions.removeDay(ymd(d))}
                      onClick={() => setDays(days.filter((x) => x !== d))}
                    >
                      <XIcon aria-hidden />
                    </IconButton>
                  </li>
                ))}
              </ul>
            )}
            <div className="flex gap-2">
              <Input
                id="edition-day"
                type="date"
                value={pick}
                onChange={(e) => setPick(e.target.value)}
                className="min-w-0 flex-1"
              />
              <Button
                type="button"
                variant="outline"
                disabled={!pick || days.includes(pick)}
                onClick={() => {
                  setDays(allDays);
                  setPick('');
                }}
              >
                {TEXTS.common.add}
              </Button>
            </div>
          </div>
          <div className="grid gap-1.5">
            <Label htmlFor="edition-prep">
              {T.prepStartLabel(year?.prepFrom ? '' : T.optionalHint)}
            </Label>
            {/* 一度決めた準備の開始は、変えられるが外せない（10-FR-01） */}
            <Input
              id="edition-prep"
              type="date"
              required={!!year?.prepFrom}
              value={prepFrom}
              onChange={(e) => setPrepFrom(e.target.value)}
            />
          </div>
          {firstCurrent && (
            <p className="text-muted-foreground text-sm">{T.createMakesCurrentNote}</p>
          )}
          {(problem || error) && <ErrorAlert>{problem || error}</ErrorAlert>}
          <DialogFooter>
            <Button type="button" variant="outline" onClick={onClose}>
              {T.cancelButton}
            </Button>
            <Button type="submit" disabled={pending}>
              {year ? TEXTS.common.save : TEXTS.common.create}
            </Button>
          </DialogFooter>
        </form>
      </DialogContent>
    </Dialog>
  );
}
