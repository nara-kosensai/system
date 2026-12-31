import { useState } from 'react';
import { ChevronRight } from 'lucide-react';
import { useRevalidator } from 'react-router';
import {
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
} from '@kosensai/ui';
import { useConfirm } from '@/components/ConfirmDialog';
import { Empty, ErrorAlert } from '@/components/Page';
import { isoToJstInput, jstInputToIso, mdhm } from '@/lib/datetime';
import {
  dueExtensionApi,
  validExtension,
  type DueCandidate,
  type DueExtension,
  type DueExtensions,
} from '@/lib/dueExtensions';
import { TEXTS } from '@/lib/texts';
import { useAction } from '@/lib/useAction';

const T = TEXTS.dueExtension;

/** 団体ごとの締切の延長（11-FR-87。管理者だけ）。フォームごとの表に置く */
export function DueExtensionSection({
  requirementId,
  data,
  candidates,
}: {
  requirementId: string;
  data: DueExtensions;
  candidates: DueCandidate[];
}) {
  const { revalidate } = useRevalidator();
  const [open, setOpen] = useState<{ item?: DueExtension } | null>(null);
  if (!data.dueAt) return null;
  return (
    <section className="space-y-2">
      <div className="flex items-center justify-between gap-3">
        <h2 className="text-sm font-bold">{T.title}</h2>
        <Button variant="outline" className="h-11 sm:h-9" onClick={() => setOpen({})}>
          {T.add}
        </Button>
      </div>
      {data.items.length > 0 && (
        <ul className="bg-card divide-y rounded-lg border">
          {data.items.map((e) => (
            <li key={e.participationId}>
              <button
                type="button"
                className="hover:bg-accent/60 flex min-h-14 w-full items-center gap-3 px-3 py-2 text-left"
                onClick={() => setOpen({ item: e })}
              >
                <span className="min-w-0 flex-1">
                  <span className="block text-sm font-medium break-words">
                    {e.participationName}
                    <span className="text-muted-foreground ml-2 text-xs font-normal">
                      {e.organizationName}
                    </span>
                  </span>
                  <span className="text-muted-foreground block text-xs break-words">
                    <span className="tabular-nums">{T.until(mdhm(e.dueAt))}</span>
                    {e.reason && TEXTS.reviewDueExtensions.dueExtensionReason(e.reason)}
                  </span>
                </span>
                <ChevronRight className="text-muted-foreground size-4 shrink-0" aria-hidden />
              </button>
            </li>
          ))}
        </ul>
      )}
      {open && (
        <ExtendDialog
          requirementId={requirementId}
          dueAt={data.dueAt}
          item={open.item}
          candidates={candidates}
          onClose={() => setOpen(null)}
          onSaved={() => {
            setOpen(null);
            void revalidate();
          }}
        />
      )}
    </section>
  );
}

function ExtendDialog({
  requirementId,
  dueAt,
  item,
  candidates,
  onClose,
  onSaved,
}: {
  requirementId: string;
  dueAt: string;
  /** 延ばしてある団体を直すとき */
  item?: DueExtension;
  candidates: DueCandidate[];
  onClose: () => void;
  onSaved: () => void;
}) {
  const confirm = useConfirm();
  const { run, pending, error } = useAction();
  const [picked, setPicked] = useState<string[]>(item ? [item.participationId] : []);
  const [word, setWord] = useState('');
  const [at, setAt] = useState(isoToJstInput(item?.dueAt ?? dueAt));
  const [reason, setReason] = useState(item?.reason ?? '');
  const iso = jstInputToIso(at);
  const valid = validExtension(iso, dueAt);
  const touched = at !== isoToJstInput(item?.dueAt ?? dueAt);
  const shown = candidates.filter((c) =>
    `${c.participationName} ${c.organizationName}`.includes(word.trim()),
  );

  const save = () =>
    void run(
      () =>
        dueExtensionApi.extend(requirementId, {
          participationIds: picked,
          dueAt: iso!,
          reason: reason.trim(),
        }),
      { success: T.saved, onSuccess: onSaved },
    );
  const cancel = async () => {
    if (!item) return;
    const ok = await confirm({
      title: T.cancelTitle(item.participationName),
      description: T.cancelNote(mdhm(dueAt)),
      confirmLabel: T.cancel,
      destructive: true,
    });
    if (ok)
      void run(() => dueExtensionApi.cancel(requirementId, item.participationId), {
        success: T.canceled,
        onSuccess: onSaved,
      });
  };

  return (
    <Dialog open onOpenChange={(o) => !o && onClose()}>
      <DialogContent className="max-h-[90vh] overflow-y-auto">
        <DialogHeader>
          <DialogTitle className="break-words">{item?.participationName ?? T.title}</DialogTitle>
          <DialogDescription>{T.original(mdhm(dueAt))}</DialogDescription>
        </DialogHeader>
        <form
          className="grid gap-4"
          onSubmit={(e) => {
            e.preventDefault();
            if (valid && picked.length > 0) save();
          }}
        >
          {!item && (
            <fieldset className="grid min-w-0 gap-1.5">
              <legend className="mb-1.5 text-sm font-medium">{T.orgs(picked.length)}</legend>
              <Input
                type="search"
                className="h-11 sm:h-9"
                placeholder={T.search}
                aria-label={T.search}
                value={word}
                onChange={(e) => setWord(e.target.value)}
                onKeyDown={(e) => e.key === 'Enter' && e.preventDefault()}
              />
              {shown.length === 0 ? (
                <Empty>{T.noOrg}</Empty>
              ) : (
                <ul className="max-h-56 divide-y overflow-y-auto rounded-md border">
                  {shown.map((c) => (
                    <li key={c.participationId}>
                      <Label className="flex min-h-11 items-center gap-3 px-3 py-1.5 text-sm">
                        <Checkbox
                          checked={picked.includes(c.participationId)}
                          onCheckedChange={(on) =>
                            setPicked((p) =>
                              on === true
                                ? [...p, c.participationId]
                                : p.filter((x) => x !== c.participationId),
                            )
                          }
                        />
                        <span className="min-w-0 flex-1 break-words">
                          {c.participationName}
                          <span className="text-muted-foreground ml-2 text-xs font-normal">
                            {c.organizationName}
                          </span>
                        </span>
                        {!c.open && (
                          <span className="text-muted-foreground shrink-0 text-xs">{T.done}</span>
                        )}
                      </Label>
                    </li>
                  ))}
                </ul>
              )}
            </fieldset>
          )}
          <div className="grid gap-1.5">
            <Label htmlFor="extended-due">{T.dueAt}</Label>
            <Input
              id="extended-due"
              type="datetime-local"
              required
              className="h-11 sm:h-9"
              min={isoToJstInput(dueAt)}
              value={at}
              aria-invalid={touched && !valid}
              onChange={(e) => setAt(e.target.value)}
            />
            {touched && !valid && <p className="text-destructive text-sm">{T.invalid}</p>}
          </div>
          <div className="grid gap-1.5">
            <Label htmlFor="extended-reason">{T.reason}</Label>
            <Input
              id="extended-reason"
              className="h-11 sm:h-9"
              maxLength={200}
              value={reason}
              onChange={(e) => setReason(e.target.value)}
            />
          </div>
          {error && <ErrorAlert>{error}</ErrorAlert>}
          <DialogFooter>
            {item && (
              <Button
                type="button"
                variant="outline"
                className="text-destructive h-11 sm:mr-auto sm:h-9"
                disabled={pending}
                onClick={() => void cancel()}
              >
                {T.cancel}
              </Button>
            )}
            <Button type="button" variant="outline" className="h-11 sm:h-9" onClick={onClose}>
              {TEXTS.common.cancel}
            </Button>
            <Button
              type="submit"
              className="h-11 sm:h-9"
              disabled={!valid || picked.length === 0 || pending}
            >
              {item ? TEXTS.common.save : T.save}
            </Button>
          </DialogFooter>
        </form>
      </DialogContent>
    </Dialog>
  );
}
