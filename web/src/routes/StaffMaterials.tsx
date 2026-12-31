import { useEffect, useState } from 'react';
import { ChevronRight, Plus } from 'lucide-react';
import { useLoaderData, useRevalidator, useSearchParams } from 'react-router';
import {
  Badge,
  Button,
  Checkbox,
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
  Input,
  Label,
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
  Textarea,
} from '@kosensai/ui';
import { useConfirm } from '@/components/ConfirmDialog';
import { AttachmentList } from '@/components/FilePreview';
import { toBase64 } from '@/components/forms/FileField';
import { Empty, ErrorAlert, Page, PageHeader } from '@/components/Page';
import { TargetConditions } from '@/components/TargetConditions';
import { NOTICE_FILE_ACCEPT } from '@/lib/announcements';
import { mdhm } from '@/lib/datetime';
import { TARGET_KIND_OPTIONS, targetsLabel } from '@/lib/documentsAdmin';
import type { NoticeAttachment } from '@/lib/inbox';
import {
  EMPTY_MATERIAL,
  contentOf,
  materialApi,
  uploadMaterialFile,
  type Material,
  type MaterialContent,
  type MaterialDetail,
} from '@/lib/materials';
import type { FiscalYearRef } from '@/lib/reviews';
import { toConditions, toPicks, type TargetField } from '@/lib/targetConditions';
import { TEXTS } from '@/lib/texts';
import { useAction } from '@/lib/useAction';

export type StaffMaterialsData = {
  years: FiscalYearRef[];
  year: FiscalYearRef | null;
  items: Material[];
  /** 対象の条件に使える追加項目 */
  fields: TargetField[];
};

const T = TEXTS.materials;
const DIALOG = 'max-h-[90vh] overflow-y-auto';

type Open = { mode: 'create' } | { mode: 'detail' | 'edit' | 'replace'; material: Material } | null;

/** 資料の管理（SPEC-25）。その年度のスタッフと管理者（サーバーが判定する） */
export function StaffMaterials() {
  const { years, year, items, fields } = useLoaderData<StaffMaterialsData>();
  const { revalidate } = useRevalidator();
  const [, setParams] = useSearchParams();
  const [open, setOpen] = useState<Open>(null);
  const close = () => setOpen(null);
  const saved = () => {
    close();
    void revalidate();
  };

  return (
    <Page width="mid">
      <PageHeader title={T.title} refresh />
      {!year ? (
        <Empty>{TEXTS.staffMaterials.noEditionForMaterials}</Empty>
      ) : (
        <>
          <div className="flex flex-col gap-2 sm:flex-row sm:justify-between">
            {years.length > 1 && (
              <Select
                value={year.id}
                onValueChange={(v) => setParams({ year: String(v) }, { replace: true })}
              >
                <SelectTrigger
                  className="h-11 w-full sm:h-9 sm:w-64"
                  aria-label={TEXTS.staffMaterials.materialsEditionLabel}
                >
                  <SelectValue />
                </SelectTrigger>
                <SelectContent>
                  {years.map((y) => (
                    <SelectItem key={y.id} value={y.id}>
                      {TEXTS.staffMaterials.materialsEditionOption(
                        y.number,
                        y.isCurrent ? TEXTS.staffMaterials.materialsCurrentEdition : '',
                      )}
                    </SelectItem>
                  ))}
                </SelectContent>
              </Select>
            )}
            <Button className="h-11 sm:h-9" onClick={() => setOpen({ mode: 'create' })}>
              <Plus aria-hidden />
              {T.add}
            </Button>
          </div>
          {items.length === 0 ? (
            <Empty>{T.empty}</Empty>
          ) : (
            <ul className="bg-card divide-y rounded-lg border">
              {items.map((m) => (
                <li key={m.id}>
                  <button
                    type="button"
                    className="hover:bg-accent/60 flex min-h-14 w-full items-center gap-3 px-3 py-3 text-left"
                    onClick={() => setOpen({ mode: 'detail', material: m })}
                  >
                    <span className="min-w-0 flex-1 space-y-1">
                      <span className="block text-sm font-bold break-words">{m.title}</span>
                      <span className="flex flex-wrap items-center gap-2">
                        <Badge variant="secondary">
                          {targetsLabel(m.targetKinds, m.targetConditions)}
                        </Badge>
                        <span className="text-muted-foreground text-xs">{mdhm(m.updatedAt)}</span>
                        {m.askConfirm && (
                          <span className="text-muted-foreground text-xs tabular-nums">
                            {T.confirmedCount(m.confirmedCount, m.targetCount)}
                          </span>
                        )}
                      </span>
                    </span>
                    <ChevronRight className="text-muted-foreground size-4 shrink-0" aria-hidden />
                  </button>
                </li>
              ))}
            </ul>
          )}
          {open?.mode === 'create' && (
            <ContentDialog year={year} fields={fields} onClose={close} onSaved={saved} />
          )}
          {open?.mode === 'edit' && (
            <ContentDialog
              year={year}
              fields={fields}
              material={open.material}
              onClose={close}
              onSaved={saved}
            />
          )}
          {open?.mode === 'replace' && (
            <ReplaceDialog material={open.material} onClose={close} onSaved={saved} />
          )}
          {open?.mode === 'detail' && (
            <DetailDialog
              material={open.material}
              onClose={close}
              onEdit={() => setOpen({ mode: 'edit', material: open.material })}
              onReplace={() => setOpen({ mode: 'replace', material: open.material })}
              onRemoved={saved}
            />
          )}
        </>
      )}
    </Page>
  );
}

/** ラベルつきのチェックボックス（押せる高さを 44px にそろえる） */
function CheckRow({
  label,
  checked,
  onChange,
}: {
  label: string;
  checked: boolean;
  onChange: (v: boolean) => void;
}) {
  return (
    <Label className="flex min-h-11 items-center gap-3 text-sm sm:min-h-9">
      <Checkbox checked={checked} onCheckedChange={(v) => onChange(v === true)} />
      {label}
    </Label>
  );
}

/** ファイルを一つ選んで上げる。上げ終わるまで保存できない（onBusy） */
function FilePick({
  file,
  onFile,
  onBusy,
}: {
  file: NoticeAttachment | null;
  onFile: (f: NoticeAttachment | null) => void;
  onBusy: (busy: boolean) => void;
}) {
  const { run, pending, error } = useAction();
  const pick = async (f: File) => {
    onBusy(true);
    const r = await run(() => uploadMaterialFile(f, toBase64));
    onBusy(false);
    if (r.ok) onFile(r.value);
  };
  return (
    <div className="grid gap-1.5">
      <Label htmlFor="material-file">{T.file}</Label>
      {file ? (
        <AttachmentList attachments={[file]} onRemove={() => onFile(null)} />
      ) : (
        <Input
          id="material-file"
          type="file"
          accept={NOTICE_FILE_ACCEPT}
          disabled={pending}
          className="h-11 max-w-full text-sm sm:h-9"
          onChange={(e) => {
            const f = e.target.files?.[0];
            e.target.value = '';
            if (f) void pick(f);
          }}
        />
      )}
      {pending && <p className="text-muted-foreground text-sm">{T.uploading}</p>}
      {error && <ErrorAlert>{error}</ErrorAlert>}
    </div>
  );
}

/** 資料の追加と編集。編集ではファイルを変えない（差し替えで変える） */
function ContentDialog({
  year,
  fields,
  material,
  onClose,
  onSaved,
}: {
  year: FiscalYearRef;
  fields: TargetField[];
  material?: Material;
  onClose: () => void;
  onSaved: () => void;
}) {
  const { run, pending, error } = useAction();
  const [form, setForm] = useState<MaterialContent>(
    material ? contentOf(material) : EMPTY_MATERIAL,
  );
  const [file, setFile] = useState<NoticeAttachment | null>(null);
  const [notify, setNotify] = useState(true);
  const [busy, setBusy] = useState(false);
  const set = (patch: Partial<MaterialContent>) => setForm((f) => ({ ...f, ...patch }));
  // 追加項目は種類ごとに違うので、条件は種類が一つのときだけ
  const conditionFields =
    form.targetKinds.length === 1 ? fields.filter((f) => f.kind === form.targetKinds[0]) : [];
  const ready =
    form.title.trim() !== '' && form.targetKinds.length > 0 && (!!material || !!file) && !busy;

  const save = () =>
    void run(
      async () => {
        const body = { ...form, title: form.title.trim(), description: form.description.trim() };
        if (material) await materialApi.update(material.id, body);
        else if (file)
          await materialApi.create({ ...body, fiscalYearId: year.id, fileId: file.id, notify });
      },
      { success: material ? T.saved : T.added, onSuccess: onSaved },
    );

  return (
    <Dialog open onOpenChange={(o) => !o && onClose()}>
      <DialogContent className={DIALOG} aria-describedby={undefined}>
        <DialogHeader>
          <DialogTitle>{material ? T.edit : T.add}</DialogTitle>
        </DialogHeader>
        <form
          className="grid gap-4"
          onSubmit={(e) => {
            e.preventDefault();
            if (ready) save();
          }}
        >
          <div className="grid gap-1.5">
            <Label htmlFor="material-title">{T.name}</Label>
            <Input
              id="material-title"
              required
              maxLength={100}
              value={form.title}
              onChange={(e) => set({ title: e.target.value })}
            />
          </div>
          {!material && <FilePick file={file} onFile={setFile} onBusy={setBusy} />}
          <div className="grid gap-1.5">
            <Label htmlFor="material-description">{T.description}</Label>
            <Textarea
              id="material-description"
              rows={3}
              maxLength={500}
              value={form.description}
              onChange={(e) => set({ description: e.target.value })}
            />
          </div>
          <fieldset>
            <legend className="text-sm font-medium">{T.target}</legend>
            <div className="flex flex-wrap gap-x-5">
              {TARGET_KIND_OPTIONS.map((o) => (
                <CheckRow
                  key={o.value}
                  label={o.label}
                  checked={form.targetKinds.includes(o.value)}
                  onChange={(on) =>
                    // 種類を変えたら、前の種類の条件は合わないので外す
                    set({
                      targetKinds: TARGET_KIND_OPTIONS.map((x) => x.value).filter((k) =>
                        k === o.value ? on : form.targetKinds.includes(k),
                      ),
                      targetConditions: [],
                    })
                  }
                />
              ))}
            </div>
          </fieldset>
          {conditionFields.length > 0 && (
            <div className="grid gap-2">
              <span className="text-sm font-medium">{TEXTS.adminForm.targetConditions}</span>
              <TargetConditions
                fields={conditionFields}
                value={toPicks(form.targetConditions)}
                onChange={(p) => set({ targetConditions: toConditions(conditionFields, p) })}
              />
            </div>
          )}
          <div>
            <CheckRow
              label={T.askConfirm}
              checked={form.askConfirm}
              onChange={(v) => set({ askConfirm: v })}
            />
            {!material && <CheckRow label={T.notify} checked={notify} onChange={setNotify} />}
          </div>
          {error && <ErrorAlert>{error}</ErrorAlert>}
          <DialogFooter>
            <Button type="button" variant="outline" className="h-11 sm:h-9" onClick={onClose}>
              {TEXTS.common.cancel}
            </Button>
            <Button type="submit" className="h-11 sm:h-9" disabled={!ready || pending}>
              {material ? TEXTS.common.save : T.addShort}
            </Button>
          </DialogFooter>
        </form>
      </DialogContent>
    </Dialog>
  );
}

/** ファイルの差し替え。確認を求めている資料は、確認が取り直しになる */
function ReplaceDialog({
  material,
  onClose,
  onSaved,
}: {
  material: Material;
  onClose: () => void;
  onSaved: () => void;
}) {
  const { run, pending, error } = useAction();
  const [file, setFile] = useState<NoticeAttachment | null>(null);
  const [notify, setNotify] = useState(true);
  const [busy, setBusy] = useState(false);
  return (
    <Dialog open onOpenChange={(o) => !o && onClose()}>
      <DialogContent className={DIALOG} aria-describedby={undefined}>
        <DialogHeader>
          <DialogTitle>{T.replace}</DialogTitle>
          <DialogDescription className="break-words">{material.title}</DialogDescription>
        </DialogHeader>
        <FilePick file={file} onFile={setFile} onBusy={setBusy} />
        <CheckRow label={T.notify} checked={notify} onChange={setNotify} />
        {material.askConfirm && material.confirmedCount > 0 && (
          <p className="text-sm">{T.confirmReset(material.confirmedCount)}</p>
        )}
        {error && <ErrorAlert>{error}</ErrorAlert>}
        <DialogFooter>
          <Button variant="outline" className="h-11 sm:h-9" onClick={onClose}>
            {TEXTS.common.cancel}
          </Button>
          <Button
            className="h-11 sm:h-9"
            disabled={!file || busy || pending}
            onClick={() =>
              file &&
              void run(() => materialApi.replace(material.id, { fileId: file.id, notify }), {
                success: T.replaced,
                onSuccess: onSaved,
              })
            }
          >
            {T.replace}
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  );
}

/** 資料の中身・版・団体ごとの確認 */
function DetailDialog({
  material: m,
  onClose,
  onEdit,
  onReplace,
  onRemoved,
}: {
  material: Material;
  onClose: () => void;
  onEdit: () => void;
  onReplace: () => void;
  onRemoved: () => void;
}) {
  const confirm = useConfirm();
  const { run, pending, error } = useAction();
  const [data, setData] = useState<MaterialDetail | null>(null);
  const [failed, setFailed] = useState('');

  useEffect(() => {
    let alive = true;
    materialApi
      .get(m.id)
      .then((d) => alive && setData(d))
      .catch((e: unknown) => alive && setFailed(e instanceof Error ? e.message : String(e)));
    return () => {
      alive = false;
    };
  }, [m.id]);

  const remove = async () => {
    const ok = await confirm({
      title: T.removeTitle(m.title),
      description: T.removeNote,
      confirmLabel: TEXTS.common.delete,
      destructive: true,
    });
    if (ok) void run(() => materialApi.remove(m.id), { success: T.removed, onSuccess: onRemoved });
  };

  const old = data?.versions.filter((v) => v.number !== m.version) ?? [];
  return (
    <Dialog open onOpenChange={(o) => !o && onClose()}>
      <DialogContent className={DIALOG} aria-describedby={undefined}>
        <DialogHeader>
          <DialogTitle className="break-words">{m.title}</DialogTitle>
          <DialogDescription>
            {TEXTS.staffMaterials.materialDetailHeading(
              targetsLabel(m.targetKinds, m.targetConditions),
              T.version(m.version),
              mdhm(m.updatedAt),
            )}
          </DialogDescription>
        </DialogHeader>
        {m.description && (
          <p className="text-sm break-words whitespace-pre-wrap">{m.description}</p>
        )}
        <AttachmentList attachments={[m.file]} />
        <div className="grid grid-cols-3 gap-2">
          <Button variant="outline" className="h-11 sm:h-9" onClick={onReplace}>
            {T.replace}
          </Button>
          <Button variant="outline" className="h-11 sm:h-9" onClick={onEdit}>
            {TEXTS.common.edit}
          </Button>
          <Button
            variant="outline"
            className="text-destructive h-11 sm:h-9"
            disabled={pending}
            onClick={() => void remove()}
          >
            {TEXTS.common.delete}
          </Button>
        </div>
        {(error || failed) && <ErrorAlert>{error || failed}</ErrorAlert>}
        {!data && !failed && (
          <p className="text-muted-foreground text-sm">
            {TEXTS.staffMaterials.materialDetailLoading}
          </p>
        )}
        {data && (
          <section className="space-y-2">
            <h3 className="text-sm font-bold">
              {m.askConfirm
                ? T.confirmedCount(m.confirmedCount, m.targetCount)
                : T.targetCount(m.targetCount)}
            </h3>
            {data.organizations.length === 0 ? (
              <Empty>{T.noTarget}</Empty>
            ) : (
              <ul className="max-h-64 divide-y overflow-y-auto rounded-md border">
                {data.organizations.map((o) => (
                  <li
                    key={o.participationId}
                    className="flex items-center justify-between gap-3 px-3 py-2 text-sm"
                  >
                    <span className="min-w-0 break-words">
                      {o.name}
                      <span className="text-muted-foreground ml-2 text-xs">
                        {o.organizationName}
                      </span>
                    </span>
                    {m.askConfirm && (
                      <span
                        className={
                          o.confirmedAt
                            ? 'text-muted-foreground shrink-0 text-xs'
                            : 'text-destructive shrink-0 text-xs'
                        }
                      >
                        {o.confirmedAt ? `${mdhm(o.confirmedAt)} ${o.confirmedBy}` : T.unconfirmed}
                      </span>
                    )}
                  </li>
                ))}
              </ul>
            )}
          </section>
        )}
        {old.length > 0 && (
          <section className="space-y-2">
            <h3 className="text-sm font-bold">{T.oldVersions}</h3>
            {old.map((v) => (
              <div key={v.number} className="space-y-1">
                <p className="text-muted-foreground text-xs">
                  {TEXTS.staffMaterials.materialVersionHistory(
                    T.version(v.number),
                    mdhm(v.createdAt),
                    v.createdBy,
                  )}
                </p>
                <AttachmentList attachments={[v.file]} />
              </div>
            ))}
          </section>
        )}
      </DialogContent>
    </Dialog>
  );
}
