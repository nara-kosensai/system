import { useLoaderData, useLocation, useNavigate } from 'react-router';
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
  StatusBadge,
} from '@kosensai/ui';
import { Empty, Notice, Page, PageHeader, Section } from '@/components/Page';
import {
  TARGET_KIND_OPTIONS,
  formApi,
  requirementApi,
  targetsLabel,
  type Requirement,
} from '@/lib/documentsAdmin';
import { mdhm } from '@/lib/datetime';
import { fetchDepartments, type DepartmentRef } from '@/lib/reviewStatus';
import {
  countLabel,
  resultFields,
  resultFilterOf,
  resultQuery,
  resultApi,
  type ResultField,
  type ResultFilter,
  type Tally,
} from '@/lib/formResults';
import { TEXTS } from '@/lib/texts';

const T = TEXTS.adminFormResults;

export type FormResultsData = {
  requirement: Requirement;
  schema: Record<string, unknown>;
  tallies: Tally[];
  filter: ResultFilter;
  /** 所管部門の一覧（管理者だけ取れる。取れなければ空で、絞り込みを出さない） */
  departments: DepartmentRef[];
};

/**
 * 集計の画面の読み込み（絞り込みは URL に入れる。検索部分が変わると、loader が取り直す）。
 * 要件と様式の定義（項目の名前・選択肢の順）と、集計。
 */
export async function loadFormResults(
  requirementId: string,
  search: string,
): Promise<FormResultsData> {
  const filter = resultFilterOf(search);
  const requirement = await requirementApi.get(requirementId);
  const [version, tallies, departments] = await Promise.all([
    formApi.version(requirement.formVersionId),
    resultApi.aggregate(requirementId, filter),
    fetchDepartments(requirement.fiscalYearId).catch((): DepartmentRef[] => []),
  ]);
  return { requirement, schema: version.schema, tallies, filter, departments };
}

/** フォームの集計（SPEC-11 11-FR-76・77。グラフ（棒）・自由記述の一覧・絞り込み・CSV） */
export function AdminFormResults() {
  const data = useLoaderData<FormResultsData>();
  const { requirement, filter } = data;
  const navigate = useNavigate();
  const location = useLocation();
  const fields = resultFields(data.schema, data.tallies);

  const setFilter = (patch: Partial<ResultFilter>) => {
    const next = { ...filter, ...patch };
    void navigate(`${location.pathname}${resultQuery(next)}`, { replace: true });
  };

  const csvHref = resultApi.csvHref(requirement.id, filter);
  const xlsxHref = resultApi.xlsxHref(requirement.id, filter);
  const backTo = `/admin/forms?edition=${encodeURIComponent(requirement.fiscalYearId)}`;

  return (
    <Page wide>
      <PageHeader
        title={requirement.name}
        back={{ to: backTo, label: T.formsBackLink }}
        badges={
          <>
            <StatusBadge tone="neutral">
              {targetsLabel(requirement.targetKinds, requirement.targetConditions)}
            </StatusBadge>
            <StatusBadge tone={requirement.status === 'published' ? 'success' : 'neutral'}>
              {requirement.status === 'published' ? T.publishedStatusBadge : T.draftStatusBadge}
            </StatusBadge>
          </>
        }
        note={requirement.dueAt ? T.deadlineNote(mdhm(requirement.dueAt)) : undefined}
        actions={
          <div className="flex flex-wrap gap-2">
            {/* 出力は管理者だけ（絞り込みと同じ中身。回答者の列は公開の設定に従う） */}
            <a
              href={csvHref}
              download
              className="border-input bg-background hover:bg-accent inline-flex h-11 items-center rounded-md border px-4 text-sm font-medium"
            >
              CSV
            </a>
            <a
              href={xlsxHref}
              download
              className="border-input bg-background hover:bg-accent inline-flex h-11 items-center rounded-md border px-4 text-sm font-medium"
            >
              Excel
            </a>
          </div>
        }
      />

      {requirement.status !== 'published' && (
        <Notice kind="info" title={T.notPublishedTitle}>
          {T.notPublishedNotice}
        </Notice>
      )}

      <Section title={T.filterTitle}>
        <div className="grid gap-4 sm:grid-cols-2">
          <div className="grid gap-1.5">
            <span className="text-sm font-medium">{T.orgTypeLabel}</span>
            <Select
              value={filter.kind || 'all'}
              onValueChange={(v) =>
                setFilter({ kind: v === 'all' || !v ? '' : (v as ResultFilter['kind']) })
              }
            >
              <SelectTrigger aria-label={T.orgTypeFilterAria} className="w-full">
                <SelectValue />
              </SelectTrigger>
              <SelectContent>
                <SelectItem value="all">{T.allOption}</SelectItem>
                {TARGET_KIND_OPTIONS.map((o) => (
                  <SelectItem key={o.value} value={o.value}>
                    {o.label}
                  </SelectItem>
                ))}
              </SelectContent>
            </Select>
          </div>
          {data.departments.length > 0 && (
            <div className="grid gap-1.5">
              <span className="text-sm font-medium">{T.departmentLabel}</span>
              <Select
                value={filter.ownerDepartmentId || 'all'}
                onValueChange={(v) => setFilter({ ownerDepartmentId: v === 'all' || !v ? '' : v })}
              >
                <SelectTrigger aria-label={T.departmentFilterAria} className="w-full">
                  <SelectValue />
                </SelectTrigger>
                <SelectContent>
                  <SelectItem value="all">{T.allOption}</SelectItem>
                  {data.departments.map((d) => (
                    <SelectItem key={d.id} value={d.id}>
                      {d.name}
                    </SelectItem>
                  ))}
                </SelectContent>
              </Select>
            </div>
          )}
          <div className="grid gap-1.5">
            <span className="text-sm font-medium">{T.answerStatusLabel}</span>
            <Select value={filter.answered} onValueChange={(v) => v && setFilter({ answered: v })}>
              <SelectTrigger aria-label={T.answerStatusFilterAria} className="w-full">
                <SelectValue />
              </SelectTrigger>
              <SelectContent>
                <SelectItem value="all">{T.allOption}</SelectItem>
                <SelectItem value="yes">{T.answeredOption}</SelectItem>
                <SelectItem value="no">{T.unansweredOption}</SelectItem>
              </SelectContent>
            </Select>
          </div>
        </div>
      </Section>

      {fields.length === 0 ? (
        <Empty>{T.noFields}</Empty>
      ) : (
        fields.map((f) => <FieldResult key={f.key} field={f} />)
      )}
    </Page>
  );
}

/** 項目の集計（選択・段階評価は棒、数値は合計と平均、自由記述は一覧） */
function FieldResult({ field }: { field: ResultField }) {
  return (
    <Section title={field.title} aside={T.answerCount(field.answers)}>
      {field.kind === 'choice' || field.kind === 'rating' ? (
        field.answers === 0 ? (
          <Empty>{T.noAnswers}</Empty>
        ) : (
          <ul className="space-y-2">
            {field.bars.map((b) => (
              <li key={b.label} className="grid gap-1">
                <div className="flex flex-wrap justify-between gap-2 text-sm">
                  <span className="break-words">{b.label}</span>
                  <span className="text-muted-foreground tabular-nums">
                    {countLabel(b.count, b.percent)}
                  </span>
                </div>
                <div
                  className="bg-muted h-3 w-full overflow-hidden rounded-full"
                  role="img"
                  aria-label={`${b.label} ${countLabel(b.count, b.percent)}`}
                >
                  <div
                    className="bg-primary h-full rounded-full"
                    style={{ width: `${b.percent}%` }}
                  />
                </div>
              </li>
            ))}
          </ul>
        )
      ) : field.kind === 'number' ? (
        field.answers === 0 ? (
          <Empty>{T.noAnswers}</Empty>
        ) : (
          <dl className="grid grid-cols-2 gap-4 text-sm">
            <div>
              <dt className="text-muted-foreground">{T.totalLabel}</dt>
              <dd className="text-lg font-semibold tabular-nums">{field.sum}</dd>
            </div>
            <div>
              <dt className="text-muted-foreground">{T.averageLabel}</dt>
              <dd className="text-lg font-semibold tabular-nums">
                {field.average === undefined ? '—' : field.average.toFixed(2)}
              </dd>
            </div>
          </dl>
        )
      ) : field.kind === 'text' ? (
        field.texts.length === 0 ? (
          <Empty>{T.noAnswers}</Empty>
        ) : (
          <ul className="divide-y rounded-lg border">
            {field.texts.map((t, i) => (
              <li key={`${i}-${t}`} className="px-3 py-2 text-sm whitespace-pre-wrap break-words">
                {t}
              </li>
            ))}
          </ul>
        )
      ) : (
        <p className="text-muted-foreground text-sm">{T.attachmentCountNote}</p>
      )}
    </Section>
  );
}
