import { useState } from 'react';
import { Button, Label } from '@kosensai/ui';
import { GradeSelect } from '@/components/GradeSelect';
import { ErrorAlert } from '@/components/Page';
import { gradeApi, type MyGrade } from '@/lib/grade';
import { TEXTS } from '@/lib/texts';
import { useAction } from '@/lib/useAction';

const T = TEXTS.grade;

/** 設定の「学年」（10-FR-80）。登録できる人（学生）にだけ出す */
export function GradeCard({ initial }: { initial: MyGrade }) {
  const [saved, setSaved] = useState(initial.grade ?? null);
  const [grade, setGrade] = useState(saved);
  const { run, pending, error } = useAction();
  if (!initial.canRegister) return null;

  const save = () => {
    if (grade === null) return;
    void run(() => gradeApi.set(grade), { success: T.saved, onSuccess: () => setSaved(grade) });
  };

  return (
    <section className="bg-card space-y-2 rounded-lg border px-4 py-3">
      <Label htmlFor="my-grade">{T.title}</Label>
      <div className="flex max-w-xs items-center gap-2">
        <GradeSelect id="my-grade" value={grade} onChange={setGrade} disabled={pending} />
        <Button
          className="h-11 sm:h-9"
          disabled={pending || grade === null || grade === saved}
          onClick={save}
        >
          {T.save}
        </Button>
      </div>
      <p className="text-muted-foreground text-sm">{T.note}</p>
      {error && <ErrorAlert>{error}</ErrorAlert>}
    </section>
  );
}
