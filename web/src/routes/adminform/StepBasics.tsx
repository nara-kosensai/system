import type { Ref } from 'react';
import {
  Button,
  Input,
  Label,
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from '@kosensai/ui';
import { Section } from '@/components/Page';
import { TargetConditions } from '@/components/TargetConditions';
import {
  SCOPE_LABELS,
  SUBMITTER_ROLES,
  TARGET_KIND_OPTIONS,
  type RequirementForm,
  type TargetField,
  type TargetKind,
} from '@/lib/documentsAdmin';
import { toConditions, toPicks } from '@/lib/targetConditions';
import { Check, FieldError, LOCKED, Roles, toggleIn } from './fields';
import { TEXTS } from '@/lib/texts';

const T = TEXTS.adminformStepBasics;

/**
 * ① 基本情報（名前・回答を求める団体・回答の単位・役割・必須・集計）。
 * published のときは、公開後に変えられない設定（回答の単位・回答する構成員・選んだ団体）を動かさない。
 */
export function StepBasics({
  form,
  set,
  errors,
  published,
  lockedKinds,
  headingRef,
  targetFields,
}: {
  form: RequirementForm;
  set: <K extends keyof RequirementForm>(key: K, value: RequirementForm[K]) => void;
  /** 出す文（まだ確かめていない段は空） */
  errors: Partial<Record<keyof RequirementForm, string>>;
  published: boolean;
  /** 公開のときに選んであった団体（外すことはできない） */
  lockedKinds: TargetKind[];
  headingRef: Ref<HTMLHeadingElement>;
  /** 対象の条件に使える追加項目（年度の参加の追加項目。全部の種類の分） */
  targetFields: TargetField[];
}) {
  const kindOrder = TARGET_KIND_OPTIONS.map((o) => o.value);
  // 条件は、回答を求める団体が1つのときだけ（サーバーと同じ）
  const single = form.targetKinds.length === 1 ? form.targetKinds[0] : null;
  const conditionFields = single ? targetFields.filter((f) => f.kind === single) : [];
  const hasConditions = form.targetConditions.length > 0;
  // 定義から消えた項目の条件。選択肢に出ないまま残ると、だれにも届かないので、外せるようにする
  const orphaned = form.targetConditions.some((c) => !conditionFields.some((f) => f.key === c.key));
  return (
    <div className="space-y-6">
      <h2 ref={headingRef} tabIndex={-1} className="text-lg font-bold outline-none">
        {TEXTS.adminForm.stepBasics}
      </h2>
      <Section title={T.basicsTitle}>
        <div className="grid gap-4">
          <div className="grid gap-1.5">
            <Label htmlFor="fm-name">{TEXTS.common.name}</Label>
            <Input
              id="fm-name"
              maxLength={200}
              value={form.name}
              onChange={(e) => set('name', e.target.value)}
              aria-invalid={!!errors.name}
              aria-describedby={errors.name ? 'fm-name-error' : undefined}
            />
            {errors.name && <FieldError id="fm-name-error">{errors.name}</FieldError>}
          </div>
          <fieldset
            className="space-y-1"
            aria-describedby={errors.targetKinds ? 'fm-target-error' : undefined}
          >
            <legend className="text-sm font-medium">{T.targetOrgs}</legend>
            <div className="flex flex-wrap gap-x-5">
              {TARGET_KIND_OPTIONS.map((o) => {
                const locked = lockedKinds.includes(o.value);
                return (
                  <Check
                    key={o.value}
                    id={`fm-target-${o.value}`}
                    label={
                      locked ? (
                        <>
                          {o.label}
                          <span className="text-muted-foreground ml-1 text-xs">{LOCKED}</span>
                        </>
                      ) : (
                        o.label
                      )
                    }
                    disabled={locked}
                    checked={form.targetKinds.includes(o.value)}
                    onChange={(v) => {
                      set(
                        'targetKinds',
                        toggleIn<TargetKind>(form.targetKinds, o.value, v, kindOrder),
                      );
                      // 種類を変えたら、条件は空にする（前の種類の条件は合わない）
                      set('targetConditions', []);
                    }}
                  />
                );
              })}
            </div>
            {published && <p className="text-muted-foreground text-xs">{T.orgsAddOnly}</p>}
            {errors.targetKinds && (
              <FieldError id="fm-target-error">{errors.targetKinds}</FieldError>
            )}
          </fieldset>
          {single && (conditionFields.length > 0 || hasConditions) && (
            <div className="grid gap-2">
              <span className="text-sm font-medium">{TEXTS.adminForm.targetConditions}</span>
              <TargetConditions
                fields={conditionFields}
                value={toPicks(form.targetConditions)}
                disabled={published}
                onChange={(picks) => set('targetConditions', toConditions(conditionFields, picks))}
              />
              {/* 公開した後は、条件は変えられず、外すことだけできる。消えた項目の条件も、ここで外す */}
              {hasConditions && (published || orphaned) && (
                <div>
                  <Button
                    type="button"
                    variant="outline"
                    className="h-11 sm:h-8"
                    onClick={() => set('targetConditions', [])}
                  >
                    {TEXTS.adminForm.clearConditions}
                  </Button>
                </div>
              )}
            </div>
          )}
          <div className="grid gap-1.5">
            <Label htmlFor="fm-scope">
              {TEXTS.adminForm.respondentUnit}
              {published && (
                <span className="text-muted-foreground ml-2 text-xs font-normal">{LOCKED}</span>
              )}
            </Label>
            <Select
              value={form.respondentScope}
              onValueChange={(v) => v && set('respondentScope', v)}
              disabled={published}
            >
              <SelectTrigger id="fm-scope" className="w-full">
                <SelectValue />
              </SelectTrigger>
              <SelectContent>
                {(Object.keys(SCOPE_LABELS) as RequirementForm['respondentScope'][]).map((k) => (
                  <SelectItem key={k} value={k}>
                    {SCOPE_LABELS[k]}
                  </SelectItem>
                ))}
              </SelectContent>
            </Select>
          </div>
          {form.respondentScope === 'member' ? (
            <Roles
              legend={T.targetMembers}
              idPrefix="fm-respondent"
              value={form.respondentRoles}
              disabled={published}
              locked={published}
              onToggle={(role, v) =>
                set('respondentRoles', toggleIn(form.respondentRoles, role, v, SUBMITTER_ROLES))
              }
            />
          ) : (
            <Roles
              legend={T.submitRoles}
              idPrefix="fm-submitter"
              value={form.submitterRoles}
              error={errors.submitterRoles}
              onToggle={(role, v) =>
                set('submitterRoles', toggleIn(form.submitterRoles, role, v, SUBMITTER_ROLES))
              }
            />
          )}
          <Check
            id="fm-required"
            label={T.requiredHint}
            checked={form.required}
            onChange={(v) => set('required', v)}
          />
        </div>
      </Section>
    </div>
  );
}
