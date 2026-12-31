import { TEXTS } from '@/lib/texts';
import { Section } from '@/components/Page';
import {
  CONFIRM_ROLE_OPTIONS,
  DEFAULT_STAGE_DAYS,
  LATE_POLICY_LABELS,
  PASS_RULE_LABELS,
  PLEDGE_MAX_STATEMENTS,
  roleName,
  type ConfirmRole,
  type PassRule,
  type RequirementForm,
  type ReviewerRole,
  type ReviewStageDraft,
} from '@/lib/documentsAdmin';
import {
  Button,
  Input,
  Label,
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
  Textarea,
} from '@kosensai/ui';
import { ArrowDown, ArrowUp, Plus, Trash2 } from 'lucide-react';
import type { Ref } from 'react';
import { Link } from 'react-router';
import { Check, FieldError, HelpTip, LOCKED, Roles, toggleIn } from './fields';

const T = TEXTS.adminformStepSchedule;

/** 提出前の確認の役割の名前（担当教員は役割表に無いので、ここで付ける） */
export const confirmRoleName = (r: string): string =>
  r === 'supervising_teacher' ? T.confirmRoleName : roleName(r);

/**
 * ② 受付と確認（受付の開始・締切・締切後の扱い、提出前の確認、審査）。
 * published のときは、審査の段と再提出の設定を動かさない（公開後は変更不可）。
 */
export function StepSchedule({
  form,
  set,
  errors,
  stages,
  rows,
  pledgeRows,
  published,
  roles,
  query,
  headingRef,
  onStages,
}: {
  form: RequirementForm;
  set: <K extends keyof RequirementForm>(key: K, value: RequirementForm[K]) => void;
  errors: { dueAt?: string };
  stages: ReviewStageDraft[];
  /** 段ごとの文（直すものだけ。まだ確かめていない段は null） */
  rows: (string | null)[];
  /** 宣誓の文ごとの文（form.confirmPledges と同じ並び。直すものだけ） */
  pledgeRows: (string | null)[][];
  published: boolean;
  /** 審査の担当の一覧（段の選択肢） */
  roles: ReviewerRole[];
  /** 年度の指定つきの担当の画面へのリンク用 */
  query: string;
  headingRef: Ref<HTMLHeadingElement>;
  onStages: (next: ReviewStageDraft[]) => void;
}) {
  const moveStage = (i: number, d: -1 | 1) => {
    const j = i + d;
    if (j < 0 || j >= stages.length) return;
    const next = [...stages];
    [next[i], next[j]] = [next[j]!, next[i]!];
    onStages(next);
  };
  const editStage = (i: number, patch: Partial<ReviewStageDraft>) =>
    onStages(stages.map((s, k) => (k === i ? { ...s, ...patch } : s)));
  const participation = form.respondentScope === 'participation';

  /** 役割の宣誓の文（役割の順）。役割を外すと、その宣誓は消える（AdminForm の set） */
  const statementsOf = (role: ConfirmRole) =>
    form.confirmPledges.find((p) => p.role === role)?.statements ?? [];
  const setStatements = (role: ConfirmRole, statements: string[]) =>
    set('confirmPledges', [
      ...form.confirmPledges.filter((p) => p.role !== role),
      { role, statements },
    ]);

  return (
    <div className="space-y-6">
      <h2 ref={headingRef} tabIndex={-1} className="text-lg font-bold outline-none">
        {TEXTS.adminForm.stepSchedule}
      </h2>
      <Section title={T.receptionStep}>
        <div className="grid gap-4 sm:grid-cols-2">
          <div className="grid min-w-0 gap-1.5">
            <Label htmlFor="fm-opens">{T.receptionStartLabel}</Label>
            <Input
              id="fm-opens"
              type="datetime-local"
              className="min-w-0"
              value={form.opensAt}
              onChange={(e) => set('opensAt', e.target.value)}
            />
          </div>
          <div className="grid min-w-0 gap-1.5">
            <Label htmlFor="fm-due">{T.deadlineLabel}</Label>
            <Input
              id="fm-due"
              type="datetime-local"
              className="min-w-0"
              value={form.dueAt}
              onChange={(e) => set('dueAt', e.target.value)}
              aria-invalid={!!errors.dueAt}
              aria-describedby={errors.dueAt ? 'fm-due-error' : undefined}
            />
            {errors.dueAt && <FieldError id="fm-due-error">{errors.dueAt}</FieldError>}
          </div>
          <div className="grid gap-1.5 sm:col-span-2">
            <Label htmlFor="fm-late">{T.afterDeadlineLabel}</Label>
            <Select value={form.latePolicy} onValueChange={(v) => v && set('latePolicy', v)}>
              <SelectTrigger id="fm-late" className="w-full">
                <SelectValue />
              </SelectTrigger>
              <SelectContent>
                {(Object.keys(LATE_POLICY_LABELS) as RequirementForm['latePolicy'][]).map((k) => (
                  <SelectItem key={k} value={k}>
                    {LATE_POLICY_LABELS[k]}
                  </SelectItem>
                ))}
              </SelectContent>
            </Select>
          </div>
        </div>
      </Section>

      <Section title={T.preSubmitCheck}>
        {participation ? (
          <Roles<ConfirmRole>
            legend={T.checkRolesLegend}
            idPrefix="fm-confirm"
            options={CONFIRM_ROLE_OPTIONS}
            labelOf={confirmRoleName}
            value={form.confirmRoles}
            hint={T.checkRolesHint}
            onToggle={(role, v) =>
              set('confirmRoles', toggleIn(form.confirmRoles, role, v, CONFIRM_ROLE_OPTIONS))
            }
          />
        ) : (
          <p className="text-muted-foreground text-sm">{T.preCheckUnavailable}</p>
        )}
        {participation && form.confirmPledges.some((p) => p.statements.length > 0) && (
          <p className="text-muted-foreground text-sm">{TEXTS.adminForm.mustCheckAll}</p>
        )}
        {participation &&
          CONFIRM_ROLE_OPTIONS.filter((role) => form.confirmRoles.includes(role)).map((role) => {
            const statements = statementsOf(role);
            const name = confirmRoleName(role);
            const rows = pledgeRows[form.confirmPledges.findIndex((p) => p.role === role)] ?? [];
            const id = `pl-${role}`;
            return (
              <section
                key={role}
                aria-labelledby={`${id}-title`}
                className="space-y-3 rounded-lg border p-3"
              >
                <h3 id={`${id}-title`} className="text-sm font-medium">
                  {TEXTS.adminForm.pledgesOf(name)}
                </h3>
                {statements.map((text, j) => {
                  const err = rows[j];
                  const fid = `${id}-${j}`;
                  return (
                    <div key={j} className="grid min-w-0 gap-1.5">
                      <div className="flex items-center gap-2">
                        <Label htmlFor={fid}>{TEXTS.adminForm.pledge(name, j + 1)}</Label>
                        <Button
                          size="icon"
                          variant="ghost"
                          className="ml-auto size-11"
                          aria-label={TEXTS.adminForm.removePledge(name, j + 1)}
                          onClick={() =>
                            setStatements(
                              role,
                              statements.filter((_, k) => k !== j),
                            )
                          }
                        >
                          <Trash2 aria-hidden />
                        </Button>
                      </div>
                      <Textarea
                        id={fid}
                        rows={3}
                        value={text}
                        onChange={(e) =>
                          setStatements(
                            role,
                            statements.map((t, k) => (k === j ? e.target.value : t)),
                          )
                        }
                        aria-invalid={!!err}
                        aria-describedby={err ? `${fid}-error` : undefined}
                      />
                      {err && <FieldError id={`${fid}-error`}>{err}</FieldError>}
                    </div>
                  );
                })}
                <div className="flex flex-wrap items-center gap-3">
                  <Button
                    variant="outline"
                    className="h-11 sm:h-9"
                    disabled={statements.length >= PLEDGE_MAX_STATEMENTS}
                    onClick={() => setStatements(role, [...statements, ''])}
                  >
                    <Plus aria-hidden />
                    {TEXTS.adminForm.addPledge}
                  </Button>
                  {statements.length >= PLEDGE_MAX_STATEMENTS && (
                    <span className="text-muted-foreground text-xs">
                      {TEXTS.adminForm.pledgeLimit(PLEDGE_MAX_STATEMENTS)}
                    </span>
                  )}
                </div>
              </section>
            );
          })}
      </Section>

      <Section title={T.reviewStep}>
        <p className="text-muted-foreground text-sm">
          {stages.length === 0 ? T.noReviewStages : T.setReviewStages}
          {published && <span className="ml-2">{LOCKED}</span>}
        </p>
        <ol className="space-y-3">
          {stages.map((s, i) => {
            const err = rows[i];
            return (
              <li key={i} className="bg-card space-y-3 rounded-lg border p-3">
                <div className="flex flex-wrap items-center gap-2">
                  <span className="text-sm font-medium">{T.stageNumber(i + 1)}</span>
                  {!published && (
                    <div className="ml-auto flex gap-1">
                      <Button
                        size="icon"
                        variant="ghost"
                        className="size-11"
                        aria-label={T.stageMoveUp(i + 1)}
                        disabled={i === 0}
                        onClick={() => moveStage(i, -1)}
                      >
                        <ArrowUp aria-hidden />
                      </Button>
                      <Button
                        size="icon"
                        variant="ghost"
                        className="size-11"
                        aria-label={T.stageMoveDown(i + 1)}
                        disabled={i === stages.length - 1}
                        onClick={() => moveStage(i, 1)}
                      >
                        <ArrowDown aria-hidden />
                      </Button>
                      <Button
                        size="icon"
                        variant="ghost"
                        className="size-11"
                        aria-label={T.stageRemove(i + 1)}
                        onClick={() => onStages(stages.filter((_, k) => k !== i))}
                      >
                        <Trash2 aria-hidden />
                      </Button>
                    </div>
                  )}
                </div>
                <div className="grid gap-3 sm:grid-cols-3">
                  <div className="grid gap-1.5">
                    <Label htmlFor={`st-role-${i}`}>{T.stageRole}</Label>
                    <Select
                      value={s.role}
                      onValueChange={(v) => v && editStage(i, { role: v })}
                      disabled={published}
                    >
                      <SelectTrigger id={`st-role-${i}`} className="w-full">
                        <SelectValue placeholder={T.selectRolePlaceholder} />
                      </SelectTrigger>
                      <SelectContent>
                        {roles.map((r) => (
                          <SelectItem key={r.key} value={r.key}>
                            {r.name}
                          </SelectItem>
                        ))}
                      </SelectContent>
                    </Select>
                  </div>
                  <div className="grid gap-1.5">
                    <Label htmlFor={`st-pass-${i}`}>{T.passCondition}</Label>
                    <Select
                      value={s.passRule}
                      onValueChange={(v) => v && editStage(i, { passRule: v })}
                      disabled={published}
                    >
                      <SelectTrigger id={`st-pass-${i}`} className="w-full">
                        <SelectValue />
                      </SelectTrigger>
                      <SelectContent>
                        {(Object.keys(PASS_RULE_LABELS) as PassRule[]).map((k) => (
                          <SelectItem key={k} value={k}>
                            {PASS_RULE_LABELS[k]}
                          </SelectItem>
                        ))}
                      </SelectContent>
                    </Select>
                  </div>
                  <div className="grid gap-1.5">
                    <Label htmlFor={`st-days-${i}`}>{TEXTS.adminForm.deadlineBusinessDays}</Label>
                    <Input
                      id={`st-days-${i}`}
                      type="number"
                      min={1}
                      disabled={published}
                      value={s.deadlineBusinessDays}
                      onChange={(e) =>
                        editStage(i, {
                          deadlineBusinessDays: e.target.value === '' ? '' : Number(e.target.value),
                        })
                      }
                      aria-invalid={!!err}
                      aria-describedby={err ? `st-err-${i}` : undefined}
                      className="w-28"
                    />
                  </div>
                </div>
                {err && <FieldError id={`st-err-${i}`}>{err}</FieldError>}
              </li>
            );
          })}
        </ol>
        {!published && (
          <div>
            <Button
              variant="outline"
              className="h-11 sm:h-9"
              onClick={() =>
                onStages([
                  ...stages,
                  {
                    role: '',
                    passRule: 'one',
                    deadlineBusinessDays: DEFAULT_STAGE_DAYS,
                  },
                ])
              }
            >
              <Plus aria-hidden />
              {T.addStage}
            </Button>
          </div>
        )}
        {stages.length > 0 && (
          <Check
            id="fm-resubmit"
            label={
              <>
                {TEXTS.adminForm.resubmitFromStage}
                {published && <span className="text-muted-foreground ml-2 text-xs">{LOCKED}</span>}
              </>
            }
            help={
              <HelpTip label={TEXTS.adminForm.resubmitHelp}>
                <p>{T.returnToStageHelp}</p>
                <p>{TEXTS.adminForm.resubmitOff}</p>
              </HelpTip>
            }
            disabled={published}
            checked={form.resubmitFromReturnedStage}
            onChange={(v) => set('resubmitFromReturnedStage', v)}
          />
        )}
        {/* 担当がまだ無いときにも分かるよう、段がなくても出す */}
        <Button asChild variant="link" className="h-11 px-0 sm:h-9">
          <Link to={`/admin/forms/roles${query}`}>{T.manageReviewRoles}</Link>
        </Button>
      </Section>
    </div>
  );
}
