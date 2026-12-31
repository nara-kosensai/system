import { useState } from 'react';
import { Link, useLoaderData, useRevalidator } from 'react-router';
import { XIcon } from 'lucide-react';
import {
  Button,
  Checkbox,
  Input,
  Label,
  StatusBadge,
  Tabs,
  TabsContent,
  TabsList,
  TabsTrigger,
} from '@kosensai/ui';
import { useConfirm } from '@/components/ConfirmDialog';
import { ItemEditor } from '@/components/forms/ItemEditor';
import { ItemOrder } from '@/components/forms/ItemOrder';
import { Empty, ErrorAlert, Notice, Page, PageHeader, Section } from '@/components/Page';
import { JsonEditor } from './adminform/JsonEditor';
import type { Definition } from './adminform/model';
import {
  EDITION_STATUS_LABELS,
  type AdminFiscalYear,
  type PersonHit,
  type TargetKind,
  TARGET_KIND_OPTIONS,
  fromLocalInput,
  previousYearOf,
  toLocalInput,
} from '@/lib/documentsAdmin';
import {
  type BusinessCalendarDay,
  type EditionDetailData,
  type ExtraDefinition,
  type HeadcountRow,
  type RolloverResult,
  type DormancyResult,
  editionSettingsApi,
  headcountErrors,
  headcountRows,
  addDays,
  holidayError,
  nextYearOf,
  toHeadcountRules,
} from '@/lib/editionSettings';
import { roleLabel } from '@/lib/orgs';
import {
  ITEM_TYPES,
  buildForm,
  itemErrors,
  parseItems,
  sectionsOf,
  type FormItem,
  type ItemType,
} from '@/lib/forms/items';
import { useAction } from '@/lib/useAction';
import { TEXTS } from '@/lib/texts';

const T = TEXTS.adminEditionDetail;

const ymd = (date: string) => date.split('-').map(Number).join('/');

/**
 * 年度の詳細（SPEC-10 10-FR-01・10・33・45・47・49・04、SPEC-12 12-FR-22）。
 * 状態・締切・人数・追加項目・休業日・兼任の例外・前年からの写し・休眠の確認。
 * 年度の名前・会期・準備の開始は一覧の「編集」で変える。
 */
export function AdminEditionDetail() {
  const data = useLoaderData<EditionDetailData>();
  const { edition, years } = data;
  const { revalidate: reload } = useRevalidator();
  const revalidate = () => void reload();

  return (
    <Page wide>
      <PageHeader
        title={T.editionTitle(edition.number)}
        actions={
          <Link to="/admin/editions" className="text-primary text-sm underline">
            {T.backToEditions}
          </Link>
        }
      />
      <div className="grid gap-10">
        <StatusSection edition={edition} onChanged={revalidate} />
        <KindSection data={data} onChanged={revalidate} />
        <HolidaySection data={data} onChanged={revalidate} />
        <ExceptionSection data={data} onChanged={revalidate} />
        <RolloverSection edition={edition} years={years} onChanged={revalidate} />
        <DormancySection edition={edition} years={years} />
      </div>
    </Page>
  );
}

// ───────── 状態・締切 ─────────

function StatusSection({
  edition,
  onChanged,
}: {
  edition: EditionDetailData['edition'];
  onChanged: () => void;
}) {
  const confirm = useConfirm();
  const { run, pending, error } = useAction();
  const [to, setTo] = useState(edition.status);
  const [deadline, setDeadline] = useState(toLocalInput(edition.applicationDeadline));

  async function changeStatus() {
    if (to === edition.status) return;
    const ok = await confirm({
      title: T.confirmStatusChange(EDITION_STATUS_LABELS[to]),
      confirmLabel: T.changeAction,
    });
    if (ok)
      await run(() => editionSettingsApi.changeStatus(edition.id, to), {
        success: T.statusChanged,
        onSuccess: onChanged,
      });
  }

  function saveDeadline(value: string | null) {
    void run(() => editionSettingsApi.setDeadline(edition.id, value), {
      success: value ? T.deadlineSaved : T.deadlineCleared,
      onSuccess: onChanged,
    });
  }

  return (
    <Section title={T.statusAndDeadline} id="edition-status">
      {error && <ErrorAlert>{error}</ErrorAlert>}
      <div className="grid gap-6 md:grid-cols-2">
        <div className="grid gap-2">
          <Label htmlFor="edition-status-select">{T.editionStatus}</Label>
          <div className="flex flex-wrap items-center gap-2">
            <select
              id="edition-status-select"
              className="border-input bg-background h-10 rounded-md border px-3"
              value={to}
              onChange={(e) => setTo(e.target.value as AdminFiscalYear['status'])}
            >
              {(Object.keys(EDITION_STATUS_LABELS) as AdminFiscalYear['status'][]).map((s) => (
                <option key={s} value={s}>
                  {EDITION_STATUS_LABELS[s]}
                </option>
              ))}
            </select>
            <Button
              variant="outline"
              disabled={pending || to === edition.status}
              onClick={() => void changeStatus()}
            >
              {T.changeAction}
            </Button>
          </div>
          <p className="text-muted-foreground text-sm">
            {T.currentPrefix}{' '}
            <StatusBadge tone="neutral">{EDITION_STATUS_LABELS[edition.status]}</StatusBadge>
          </p>
        </div>
        <div className="grid gap-2">
          <Label htmlFor="edition-deadline">{T.applicationDeadline}</Label>
          <Input
            id="edition-deadline"
            type="datetime-local"
            value={deadline}
            onChange={(e) => setDeadline(e.target.value)}
            className="max-w-xs"
          />
          <div className="flex flex-wrap gap-2">
            <Button
              disabled={pending || !deadline}
              onClick={() => saveDeadline(fromLocalInput(deadline) ?? null)}
            >
              {T.saveDeadline}
            </Button>
            <Button
              variant="outline"
              disabled={pending || !edition.applicationDeadline}
              onClick={() => {
                setDeadline('');
                saveDeadline(null);
              }}
            >
              {T.clearDeadline}
            </Button>
          </div>
        </div>
      </div>
    </Section>
  );
}

// ───────── 参加の種類ごとの人数と追加項目 ─────────

function KindSection({ data, onChanged }: { data: EditionDetailData; onChanged: () => void }) {
  const { edition } = data;
  const [kind, setKind] = useState<TargetKind>('shop');
  const [rowsByKind, setRows] = useState(
    () =>
      Object.fromEntries(
        TARGET_KIND_OPTIONS.map((o) => [o.value, headcountRows(data.headcount[o.value])]),
      ) as Record<TargetKind, HeadcountRow[]>,
  );
  const [extraByKind, setExtra] = useState(
    () =>
      Object.fromEntries(
        TARGET_KIND_OPTIONS.map((o) => [o.value, extraDraftOf(data.extras[o.value])]),
      ) as Record<TargetKind, ExtraDraft>,
  );
  const { run, pending, error } = useAction();

  const rows = rowsByKind[kind];
  const checks = headcountErrors(rows);

  function setRow(role: string, patch: Partial<HeadcountRow>) {
    setRows((all) => ({
      ...all,
      [kind]: all[kind].map((r) => (r.role === role ? { ...r, ...patch } : r)),
    }));
  }

  function saveHeadcount() {
    if (!checks.valid) return;
    void run(() => editionSettingsApi.setHeadcountRules(edition.id, kind, toHeadcountRules(rows)), {
      success: T.headcountSaved,
      onSuccess: onChanged,
    });
  }

  /** 今の種類の追加項目の下書きを、ひとつだけ直す */
  function patchExtra(patch: Partial<ExtraDraft>) {
    setExtra((all) => ({ ...all, [kind]: { ...all[kind], ...patch } }));
  }

  function saveExtra() {
    const ex = extraByKind[kind];
    if (ex.editable) {
      patchExtra({ showErrors: true });
      if (ex.items.some((i) => itemErrors(i).length > 0)) return;
    } else if (!ex.jsonValid) return;
    const def: ExtraDefinition = ex.editable ? buildForm(ex.items, ex.def, []) : ex.def;
    void run(() => editionSettingsApi.setExtraSchema(edition.id, kind, def), {
      success: T.extraSaved,
      onSuccess: () => {
        setExtra((all) => ({ ...all, [kind]: extraDraftOf(def) }));
        onChanged();
      },
    });
  }

  return (
    <Section title={T.kindRules} id="edition-kind">
      <KindTabs kind={kind} onChange={setKind} />
      {error && <ErrorAlert>{error}</ErrorAlert>}

      <div className="grid gap-3">
        <h3 className="font-bold">{T.headcount}</h3>
        <p className="text-muted-foreground text-sm">{T.headcountHint}</p>
        <div className="grid gap-2">
          {rows.map((r, i) => (
            <div
              key={r.role}
              className="grid grid-cols-[1fr_auto] items-center gap-2 rounded-md border p-3 md:grid-cols-[minmax(0,1fr)_6rem_6rem]"
            >
              <label className="flex items-center gap-2 text-sm font-medium">
                <Checkbox
                  checked={r.enabled}
                  onCheckedChange={(v) =>
                    setRow(r.role, {
                      enabled: v === true,
                      min: v ? (r.min === '' ? 1 : r.min) : '',
                      max: v ? (r.max === '' ? 0 : r.max) : '',
                    })
                  }
                  aria-label={T.headcountFor(roleLabel(r.role))}
                />
                {roleLabel(r.role)}
              </label>
              {r.enabled && (
                <>
                  <div className="grid gap-1">
                    <Label htmlFor={`hc-min-${kind}-${r.role}`} className="text-xs">
                      {TEXTS.adminEditionDetail.minimum}
                    </Label>
                    <Input
                      id={`hc-min-${kind}-${r.role}`}
                      type="number"
                      inputMode="numeric"
                      min={0}
                      max={999}
                      value={r.min}
                      onChange={(e) =>
                        setRow(r.role, { min: e.target.value === '' ? '' : Number(e.target.value) })
                      }
                    />
                  </div>
                  <div className="grid gap-1">
                    <Label htmlFor={`hc-max-${kind}-${r.role}`} className="text-xs">
                      {T.maxHeadcount}
                    </Label>
                    <Input
                      id={`hc-max-${kind}-${r.role}`}
                      type="number"
                      inputMode="numeric"
                      min={0}
                      max={999}
                      value={r.max}
                      onChange={(e) =>
                        setRow(r.role, { max: e.target.value === '' ? '' : Number(e.target.value) })
                      }
                    />
                    {checks.rows[i] && <p className="text-destructive text-xs">{checks.rows[i]}</p>}
                  </div>
                </>
              )}
            </div>
          ))}
        </div>
        <div>
          <Button disabled={pending || !checks.valid} onClick={saveHeadcount}>
            {TEXTS.adminEditionDetail.saveHeadcount}
          </Button>
        </div>
      </div>

      <div className="grid gap-3">
        <h3 className="font-bold">{T.orgExtraFields}</h3>
        <ExtraEditor
          draft={extraByKind[kind]}
          pending={pending}
          onPatch={patchExtra}
          onSave={saveExtra}
        />
      </div>
    </Section>
  );
}

// ───────── 団体の追加項目（フォームと同じ部品で作る） ─────────

/** 追加項目の画面で使える項目の種類（ファイル・表・セクション・台帳からの自動入力は使わない） */
const EXTRA_TYPES: readonly ItemType[] = ITEM_TYPES.filter((t) => t !== 'file' && t !== 'table');

/** 画面で直せる定義か（部品で表せる項目だけ。セクション・条件つき・自動入力などがあれば JSON のまま） */
function extraEditable(def: Definition): boolean {
  if (sectionsOf(def.uiSchema).length > 0) return false;
  return parseItems(def.schema, def.uiSchema).every(
    (i) =>
      !i.conditional &&
      i.type !== 'json' &&
      (EXTRA_TYPES as readonly string[]).includes(i.type) &&
      i.prefill === '' &&
      i.templateFileId === '',
  );
}

/** 種類ごとの追加項目の下書き（保存していない編集も持つ） */
type ExtraDraft = {
  /** 読んだ定義（書き戻すときの土台。画面で直せない部分はここに残る） */
  def: Definition;
  items: FormItem[];
  /** 部品で直せるか（偽なら JSON で直す） */
  editable: boolean;
  /** JSON の形が正しいか */
  jsonValid: boolean;
  showErrors: boolean;
};

function extraDraftOf(ext: ExtraDefinition | undefined): ExtraDraft {
  const def: Definition = { schema: ext?.schema ?? {}, uiSchema: ext?.uiSchema ?? {} };
  return {
    def,
    items: parseItems(def.schema, def.uiSchema),
    editable: extraEditable(def),
    jsonValid: true,
    showErrors: false,
  };
}

function ExtraEditor({
  draft,
  pending,
  onPatch,
  onSave,
}: {
  draft: ExtraDraft;
  pending: boolean;
  onPatch: (patch: Partial<ExtraDraft>) => void;
  onSave: () => void;
}) {
  const [tab, setTab] = useState('edit');
  return (
    <div className="grid gap-3">
      {draft.editable ? (
        <Tabs value={tab} onValueChange={setTab}>
          <TabsList aria-label={T.extraEditorTabs}>
            <TabsTrigger value="edit">{TEXTS.adminEditionDetail.extraItemDefs}</TabsTrigger>
            <TabsTrigger value="order">{T.sortTab}</TabsTrigger>
          </TabsList>
          <TabsContent value="edit" className="pt-3">
            <ItemEditor
              items={draft.items}
              onChange={(items) => onPatch({ items })}
              showErrors={draft.showErrors}
              formVersionId=""
              sections={[]}
              types={EXTRA_TYPES}
              prefill={false}
              reviewerLabel={T.committeeFillTab}
            />
          </TabsContent>
          <TabsContent value="order" className="pt-3">
            <ItemOrder items={draft.items} sections={[]} onChange={(items) => onPatch({ items })} />
          </TabsContent>
        </Tabs>
      ) : (
        <>
          <Notice>{T.extraJsonNotice}</Notice>
          <JsonEditor
            def={draft.def}
            onChange={(def) => onPatch({ def })}
            onValid={(ok) => onPatch({ jsonValid: ok })}
          />
        </>
      )}
      <div>
        <Button disabled={pending} onClick={onSave}>
          {TEXTS.adminEditionDetail.saveExtraItems}
        </Button>
      </div>
    </div>
  );
}

function KindTabs({ kind, onChange }: { kind: TargetKind; onChange: (k: TargetKind) => void }) {
  return (
    <div className="flex flex-wrap gap-2" role="group" aria-label={T.kindTabs}>
      {TARGET_KIND_OPTIONS.map((o) => (
        <Button
          key={o.value}
          size="sm"
          variant={kind === o.value ? 'default' : 'outline'}
          aria-pressed={kind === o.value}
          onClick={() => onChange(o.value)}
        >
          {o.label}
        </Button>
      ))}
    </div>
  );
}

// ───────── 休業日 ─────────

function HolidaySection({ data, onChanged }: { data: EditionDetailData; onChanged: () => void }) {
  const confirm = useConfirm();
  const { run, pending, error } = useAction();
  const { range } = data;
  const [day, setDay] = useState('');
  const [note, setNote] = useState('');
  const [problem, setProblem] = useState('');
  const holidays = data.holidays;
  const current = holidays.filter((h) => h.isHoliday);

  function add() {
    const found = holidayError(day, holidays);
    setProblem(found ?? '');
    if (found) return;
    void run(() => editionSettingsApi.setHolidays([{ day, isHoliday: true, note: note.trim() }]), {
      success: T.holidayAdded,
      onSuccess: () => {
        setDay('');
        setNote('');
        onChanged();
      },
    });
  }

  async function remove(h: BusinessCalendarDay) {
    const ok = await confirm({
      title: T.confirmReopenDay(ymd(h.day)),
      confirmLabel: T.reopenAction,
    });
    if (ok)
      await run(
        () => editionSettingsApi.setHolidays([{ day: h.day, isHoliday: false, note: '' }]),
        { success: T.dayReopened, onSuccess: onChanged },
      );
  }

  return (
    <Section title={T.holidaySection} id="edition-holiday" aside={T.holidayCount(current.length)}>
      {!range ? (
        <Empty>{T.setPeriodFirst}</Empty>
      ) : (
        <>
          <p className="text-muted-foreground text-sm">
            {T.holidayRangeHint(ymd(range.from), ymd(range.to))}
          </p>
          {error && <ErrorAlert>{error}</ErrorAlert>}
          {current.length === 0 ? (
            <Empty>{T.noHolidays}</Empty>
          ) : (
            <ul className="grid gap-2">
              {current.map((h) => (
                <li
                  key={h.day}
                  className="flex items-center justify-between gap-3 rounded-md border px-3 py-2"
                >
                  <span>
                    {ymd(h.day)}
                    {h.note && <span className="text-muted-foreground ml-2 text-sm">{h.note}</span>}
                  </span>
                  <Button
                    size="sm"
                    variant="ghost"
                    disabled={pending}
                    onClick={() => void remove(h)}
                  >
                    <XIcon aria-hidden />
                    <span className="sr-only">{T.reopenDayLabel(ymd(h.day))}</span>
                  </Button>
                </li>
              ))}
            </ul>
          )}
          <div className="grid gap-2 md:grid-cols-[12rem_1fr_auto] md:items-end">
            <div className="grid gap-1.5">
              <Label htmlFor="holiday-day">{TEXTS.common.date}</Label>
              <Input
                id="holiday-day"
                type="date"
                min={range.from}
                max={addDays(range.to, -1)}
                value={day}
                onChange={(e) => setDay(e.target.value)}
              />
            </div>
            <div className="grid gap-1.5">
              <Label htmlFor="holiday-note">{TEXTS.adminEditionDetail.memoOptional}</Label>
              <Input
                id="holiday-note"
                maxLength={100}
                placeholder={T.holidayNameExample}
                value={note}
                onChange={(e) => setNote(e.target.value)}
              />
            </div>
            <Button disabled={pending || !day} onClick={add}>
              {TEXTS.adminEditionDetail.setClosed}
            </Button>
          </div>
          {problem && <ErrorAlert>{problem}</ErrorAlert>}
        </>
      )}
    </Section>
  );
}

// ───────── 担当教員の兼任の例外 ─────────

function ExceptionSection({ data, onChanged }: { data: EditionDetailData; onChanged: () => void }) {
  const confirm = useConfirm();
  const { run, pending, error } = useAction();
  const { edition, exceptions } = data;
  const [q, setQ] = useState('');
  const [hits, setHits] = useState<PersonHit[] | null>(null);
  const [picked, setPicked] = useState<PersonHit | null>(null);
  const [reason, setReason] = useState('');
  const [problem, setProblem] = useState('');
  const [searching, setSearching] = useState(false);

  async function search() {
    setProblem('');
    if (!q.trim()) return;
    setSearching(true);
    try {
      setHits(await editionSettingsApi.searchPeople(q.trim()));
    } catch (e) {
      setProblem(e instanceof Error ? e.message : String(e));
    } finally {
      setSearching(false);
    }
  }

  function grant() {
    setProblem('');
    if (!picked) return setProblem(T.pickTeacherRequired);
    if (!reason.trim()) return setProblem(TEXTS.common.enterReason);
    void run(() => editionSettingsApi.grantException(edition.id, picked.id, reason.trim()), {
      success: T.dualRoleGranted,
      onSuccess: () => {
        setPicked(null);
        setReason('');
        setHits(null);
        setQ('');
        onChanged();
      },
    });
  }

  async function revoke(id: string) {
    const ok = await confirm({
      title: T.confirmRevokeException,
      description: T.recordKept,
      confirmLabel: T.revokeAction,
    });
    if (ok)
      await run(() => editionSettingsApi.revokeException(id), {
        success: T.revoked,
        onSuccess: onChanged,
      });
  }

  const active = exceptions.filter((e) => !e.revokedAt);

  return (
    <Section
      title={T.teacherExceptions}
      id="edition-exception"
      aside={T.exceptionCount(active.length)}
    >
      <p className="text-muted-foreground text-sm">{T.exceptionIntro}</p>
      {error && <ErrorAlert>{error}</ErrorAlert>}
      {exceptions.length === 0 ? (
        <Empty>{T.noExceptions}</Empty>
      ) : (
        <ul className="grid gap-2">
          {exceptions.map((e) => (
            <li key={e.id} className="grid gap-1 rounded-md border p-3 text-sm">
              <div className="flex items-center justify-between gap-2">
                <span className="font-medium">{e.displayName || T.unnamedPerson}</span>
                <StatusBadge tone={e.revokedAt ? 'neutral' : 'success'}>
                  {e.revokedAt ? T.revokedBadge : TEXTS.common.enabled}
                </StatusBadge>
              </div>
              <div className="text-muted-foreground flex flex-wrap items-center justify-between gap-2">
                <span>{T.exceptionMeta(e.reason, ymd(e.grantedAt.slice(0, 10)))}</span>
                {!e.revokedAt && (
                  <Button
                    size="sm"
                    variant="outline"
                    disabled={pending}
                    onClick={() => void revoke(e.id)}
                  >
                    {T.revokeAction}
                  </Button>
                )}
              </div>
            </li>
          ))}
        </ul>
      )}

      <div className="grid gap-3 rounded-md border p-4">
        <h3 className="font-bold">{T.grantDualRole}</h3>
        <div className="flex flex-wrap gap-2">
          <Input
            aria-label={T.teacherSearchLabel}
            placeholder={T.teacherSearchPlaceholder}
            value={q}
            onChange={(e) => setQ(e.target.value)}
            onKeyDown={(e) => {
              if (e.key === 'Enter') {
                e.preventDefault();
                void search();
              }
            }}
            className="min-w-0 flex-1"
          />
          <Button variant="outline" disabled={searching || !q.trim()} onClick={() => void search()}>
            {T.searchAction}
          </Button>
        </div>
        {hits &&
          (hits.length === 0 ? (
            <Empty>{T.noMatch}</Empty>
          ) : (
            <ul className="grid gap-2">
              {hits.map((h) => (
                <li key={h.id} className="flex items-center justify-between gap-2 text-sm">
                  <span>
                    {h.displayName}
                    <span className="text-muted-foreground ml-2">{h.email}</span>
                  </span>
                  <Button
                    size="sm"
                    variant={picked?.id === h.id ? 'default' : 'outline'}
                    aria-pressed={picked?.id === h.id}
                    onClick={() => setPicked(h)}
                  >
                    {T.chooseAction}
                  </Button>
                </li>
              ))}
            </ul>
          ))}
        {picked && <p className="text-sm">{T.chosenPerson(picked.displayName)}</p>}
        <div className="grid gap-1.5">
          <Label htmlFor="exception-reason">{TEXTS.common.reason}</Label>
          <Input
            id="exception-reason"
            maxLength={500}
            value={reason}
            onChange={(e) => setReason(e.target.value)}
          />
        </div>
        {problem && <ErrorAlert>{problem}</ErrorAlert>}
        <div>
          <Button disabled={pending} onClick={grant}>
            {T.grantAction}
          </Button>
        </div>
      </div>
    </Section>
  );
}

// ───────── 前年からスタッフを写す ─────────

function RolloverSection({
  edition,
  years,
  onChanged,
}: {
  edition: EditionDetailData['edition'];
  years: AdminFiscalYear[];
  onChanged: () => void;
}) {
  const confirm = useConfirm();
  const { run, pending, error } = useAction();
  const earlier = years.filter((y) => y.number < edition.number);
  const [from, setFrom] = useState(
    () => previousYearOf(years, edition)?.id ?? earlier[0]?.id ?? '',
  );
  const [result, setResult] = useState<RolloverResult | null>(null);

  async function write() {
    const src = years.find((y) => y.id === from);
    const ok = await confirm({
      title: T.confirmRolloverTitle(src?.number ?? ''),
      description: T.rolloverDescription,
      confirmLabel: TEXTS.adminEditionDetail.copy,
    });
    if (ok)
      await run(() => editionSettingsApi.rollover(edition.id, from), {
        success: T.rolloverDone,
        onSuccess: (r) => {
          setResult(r);
          onChanged();
        },
      });
  }

  return (
    <Section title={TEXTS.adminEditionDetail.copyStaffFromLastYear} id="edition-rollover">
      {earlier.length === 0 ? (
        <Empty>{T.noPreviousEdition}</Empty>
      ) : (
        <>
          <p className="text-muted-foreground text-sm">{T.rolloverIntro}</p>
          {error && <ErrorAlert>{error}</ErrorAlert>}
          <div className="flex flex-wrap items-end gap-2">
            <div className="grid gap-1.5">
              <Label htmlFor="rollover-from">{T.rolloverSource}</Label>
              <select
                id="rollover-from"
                className="border-input bg-background h-10 rounded-md border px-3"
                value={from}
                onChange={(e) => setFrom(e.target.value)}
              >
                {earlier.map((y) => (
                  <option key={y.id} value={y.id}>
                    {T.editionTitle(y.number)}
                  </option>
                ))}
              </select>
            </div>
            <Button disabled={pending || !from} onClick={() => void write()}>
              {TEXTS.adminEditionDetail.copy}
            </Button>
          </div>
          {result && (
            <p className="text-sm" role="status">
              {T.rolloverResult(result.copied, result.graduated, result.inactive, result.existing)}
            </p>
          )}
        </>
      )}
    </Section>
  );
}

// ───────── 年度末の休眠の確認 ─────────

function DormancySection({
  edition,
  years,
}: {
  edition: EditionDetailData['edition'];
  years: AdminFiscalYear[];
}) {
  const { run, pending, error } = useAction();
  const next = nextYearOf(years, edition);
  const [result, setResult] = useState<DormancyResult | null>(null);

  function count() {
    if (!next) return;
    void run(() => editionSettingsApi.dormancyCount(next.id), {
      onSuccess: (r) => setResult(r),
    });
  }

  return (
    <Section title={T.dormancyCheck} id="edition-dormancy">
      {!next ? (
        <Empty>{T.noNextEdition}</Empty>
      ) : (
        <>
          <p className="text-muted-foreground text-sm">{T.dormancyIntro(next.number)}</p>
          {error && <ErrorAlert>{error}</ErrorAlert>}
          <div>
            <Button variant="outline" disabled={pending} onClick={count}>
              {TEXTS.adminEditionDetail.countTargets}
            </Button>
          </div>
          {result && (
            <div className="grid gap-2 text-sm" role="status">
              <p className="font-medium">{TEXTS.adminEditionDetail.targetCount(result.count)}</p>
              {result.people.length > 0 && (
                <ul className="text-muted-foreground list-inside list-disc">
                  {result.people.slice(0, 50).map((p) => (
                    <li key={p.personId}>{p.displayName}</li>
                  ))}
                </ul>
              )}
            </div>
          )}
        </>
      )}
    </Section>
  );
}
