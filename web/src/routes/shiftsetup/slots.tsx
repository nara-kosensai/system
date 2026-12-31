import { useId, useState } from 'react';
import { Button, Checkbox, Input, Label } from '@kosensai/ui';
import { slotApi, type Post, type SlotEdit } from '../../api';
import { useConfirm } from '@/components/ConfirmDialog';
import { ErrorAlert } from '@/components/Page';
import { hm, md } from '@/lib/datetime';
import { useAction } from '@/lib/useAction';
import { TEXTS } from '@/lib/texts';

const T = TEXTS.shiftsetupSlots;

const toIso = (date: string, time: string) => new Date(`${date}T${time}`).toISOString();

function Field({ label, children }: { label: string; children: (id: string) => React.ReactNode }) {
  const id = useId();
  return (
    <div className="grid gap-1.5">
      <Label htmlFor={id}>{label}</Label>
      {children(id)}
    </div>
  );
}

function Checks<K extends string | number>({
  label,
  items,
  value,
  onChange,
}: {
  label: string;
  items: { key: K; label: string }[];
  value: K[];
  onChange: (v: K[]) => void;
}) {
  return (
    <fieldset>
      <legend className="text-sm font-medium">{label}</legend>
      <div className="flex flex-wrap gap-x-5">
        {items.map((x) => (
          <Label key={x.key} className="min-h-11 font-normal">
            <Checkbox
              checked={value.includes(x.key)}
              onCheckedChange={(c) =>
                // 選んだ順ではなく、並びの順に保つ
                onChange(
                  items
                    .map((i) => i.key)
                    .filter((k) => (k === x.key ? c === true : value.includes(k))),
                )
              }
            />
            {x.label}
          </Label>
        ))}
      </div>
    </fieldset>
  );
}

/** 枠を1つ追加・編集する */
export function SlotEditor({
  slot,
  date,
  onSaved,
  onCancel,
  save,
  remove,
}: {
  slot: Pick<SlotEdit, 'minPeople' | 'maxPeople'> & { startsAt?: string; endsAt?: string };
  date: string;
  onSaved: () => void;
  onCancel: () => void;
  save: (s: SlotEdit) => Promise<unknown>;
  remove?: () => Promise<unknown>;
}) {
  const [start, setStart] = useState(slot.startsAt ? hm(slot.startsAt) : '09:00');
  const [end, setEnd] = useState(slot.endsAt ? hm(slot.endsAt) : '10:00');
  const [min, setMin] = useState(slot.minPeople);
  const [max, setMax] = useState(slot.maxPeople);
  const [localError, setLocalError] = useState('');
  const { run, pending, error } = useAction();
  const confirm = useConfirm();

  function submit(e: React.FormEvent) {
    e.preventDefault();
    if (end <= start) return setLocalError(T.endAfterStartError);
    if (min > max) return setLocalError(T.minAtMostMaxError);
    setLocalError('');
    void run(
      () =>
        save({
          startsAt: toIso(date, start),
          endsAt: toIso(date, end),
          minPeople: min,
          maxPeople: max,
        }),
      { success: T.slotSavedToast, onSuccess: onSaved },
    );
  }
  async function del() {
    const ok = await confirm({
      title: T.deleteSlotTitle,
      description: T.deleteSlotBody,
      confirmLabel: TEXTS.common.delete,
      destructive: true,
    });
    if (ok) await run(remove!, { success: T.slotDeletedToast, onSuccess: onSaved });
  }

  return (
    <form className="space-y-4" onSubmit={submit}>
      <div className="grid grid-cols-2 gap-3 sm:grid-cols-4">
        <Field label={TEXTS.common.start}>
          {(id) => (
            <Input
              id={id}
              type="time"
              step={300}
              required
              value={start}
              onChange={(e) => setStart(e.target.value)}
            />
          )}
        </Field>
        <Field label={T.endLabel}>
          {(id) => (
            <Input
              id={id}
              type="time"
              step={300}
              required
              value={end}
              onChange={(e) => setEnd(e.target.value)}
            />
          )}
        </Field>
        <Field label={TEXTS.shiftPost.minCount}>
          {(id) => (
            <Input
              id={id}
              type="number"
              min={0}
              value={min}
              onChange={(e) => setMin(Number(e.target.value))}
            />
          )}
        </Field>
        <Field label={T.maxPeopleLabel}>
          {(id) => (
            <Input
              id={id}
              type="number"
              min={1}
              value={max}
              onChange={(e) => setMax(Number(e.target.value))}
            />
          )}
        </Field>
      </div>
      {(localError || error) && <ErrorAlert>{localError || error}</ErrorAlert>}
      <div className="flex justify-end gap-2">
        {remove && (
          <Button
            type="button"
            variant="destructive"
            className="mr-auto"
            disabled={pending}
            onClick={() => void del()}
          >
            {TEXTS.common.delete}
          </Button>
        )}
        <Button type="button" variant="outline" onClick={onCancel}>
          {T.closeButton}
        </Button>
        <Button type="submit" disabled={pending}>
          {pending ? T.savingButtonLabel : TEXTS.common.save}
        </Button>
      </div>
    </form>
  );
}

const GENERATED_KEY = 'hr.slotGenerator';
const GENERATED_DEFAULTS = {
  start: '09:00',
  end: '18:30',
  slotMinutes: 60,
  min: 1,
  max: 1,
};
type GeneratedValues = typeof GENERATED_DEFAULTS;

/** 前回まとめて作成したときの時間と人数（なければ初期値）。ブラウザに残す。日は毎回、日程から選ぶ */
function loadLastGenerated(): GeneratedValues {
  try {
    const v = JSON.parse(localStorage.getItem(GENERATED_KEY) ?? 'null') as Partial<GeneratedValues>;
    return { ...GENERATED_DEFAULTS, ...v };
  } catch {
    return GENERATED_DEFAULTS;
  }
}
function saveLastGenerated(v: GeneratedValues) {
  try {
    localStorage.setItem(GENERATED_KEY, JSON.stringify(v));
  } catch {
    // 保存できなくても作成には影響しない
  }
}

/** 枠をまとめて作る。日は日程の日から選ぶ（22-FR-52）。持ち場が1つなら、持ち場の選択は出さない */
export function GeneratorForm({
  posts,
  days,
  onDone,
}: {
  posts: Post[];
  days: string[];
  onDone: () => void;
}) {
  // 既定は全部の持ち場（複数選んでまとめて作れる）
  const [postIds, setPostIds] = useState<number[]>(() => posts.map((p) => p.id));
  const [last] = useState(loadLastGenerated);
  const [picked, setPicked] = useState(days);
  const [start, setStart] = useState(last.start);
  const [end, setEnd] = useState(last.end);
  const [slotMinutes, setSlotMinutes] = useState(last.slotMinutes);
  const [min, setMin] = useState(last.min);
  const [max, setMax] = useState(last.max);
  const [localError, setLocalError] = useState('');
  const { run, pending, error } = useAction();

  // 作られる枠の数（端数は枠にしない）
  const perDay = Math.floor(
    (new Date(`2000-01-01T${end}`).getTime() - new Date(`2000-01-01T${start}`).getTime()) /
      60_000 /
      Math.max(5, slotMinutes),
  );

  const total = Math.max(0, perDay) * picked.length * postIds.length;

  function submit(e: React.FormEvent) {
    e.preventDefault();
    setLocalError('');
    if (postIds.length === 0) return setLocalError(T.postRequiredError);
    if (picked.length === 0) return setLocalError(T.dayRequiredError);
    if (end <= start) return setLocalError(T.endAfterStartError);
    if (slotMinutes < 5 || slotMinutes % 5 !== 0) return setLocalError(T.slotLengthFiveMinError);
    if (min > max) return setLocalError(T.minAtMostMaxError);
    const windows = picked.map((d) => ({ startsAt: toIso(d, start), endsAt: toIso(d, end) }));
    void run(
      () => slotApi.generate({ postIds, windows, slotMinutes, minPeople: min, maxPeople: max }),
      {
        success: T.slotCreatedToast,
        onSuccess: () => {
          saveLastGenerated({ start, end, slotMinutes, min, max });
          onDone();
        },
      },
    );
  }

  return (
    <form className="space-y-4" onSubmit={submit}>
      {posts.length > 1 && (
        <Checks
          label={T.postLabel}
          items={posts.map((p) => ({ key: p.id, label: p.name }))}
          value={postIds}
          onChange={setPostIds}
        />
      )}
      <Checks
        label={T.dayLabel}
        items={days.map((d) => ({ key: d, label: md(d) }))}
        value={picked}
        onChange={setPicked}
      />
      <div className="grid grid-cols-2 gap-3">
        <Field label={TEXTS.common.start}>
          {(id) => (
            <Input
              id={id}
              type="time"
              step={300}
              required
              value={start}
              onChange={(e) => setStart(e.target.value)}
            />
          )}
        </Field>
        <Field label={T.endLabel}>
          {(id) => (
            <Input
              id={id}
              type="time"
              step={300}
              required
              value={end}
              onChange={(e) => setEnd(e.target.value)}
            />
          )}
        </Field>
      </div>
      <div className="grid grid-cols-3 gap-3">
        <Field label={T.slotMinutesLabel}>
          {(id) => (
            <Input
              id={id}
              type="number"
              min={5}
              step={5}
              value={slotMinutes}
              onChange={(e) => setSlotMinutes(Number(e.target.value))}
            />
          )}
        </Field>
        <Field label={TEXTS.shiftPost.minCount}>
          {(id) => (
            <Input
              id={id}
              type="number"
              min={0}
              value={min}
              onChange={(e) => setMin(Number(e.target.value))}
            />
          )}
        </Field>
        <Field label={T.maxPeopleLabel}>
          {(id) => (
            <Input
              id={id}
              type="number"
              min={1}
              value={max}
              onChange={(e) => setMax(Number(e.target.value))}
            />
          )}
        </Field>
      </div>
      {(localError || error) && <ErrorAlert>{localError || error}</ErrorAlert>}
      <Button type="submit" className="w-full" disabled={pending || total === 0}>
        {pending ? T.creatingLabel : TEXTS.shiftSetup.createSlots(total)}
      </Button>
    </form>
  );
}
