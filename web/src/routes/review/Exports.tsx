import { useEffect, useState, type ReactNode } from 'react';
import { useLoaderData, useNavigate } from 'react-router';
import { Button, StatusBadge } from '@kosensai/ui';
import { Empty, Notice, Page, PageHeader, Section } from '@/components/Page';
import { mdhm } from '@/lib/datetime';
import { kindLabel, type ParticipationKind } from '@/lib/orgs';
import {
  EXPORT_LABELS,
  applyJob,
  exportApi,
  exportStateLabel,
  isPending,
  type ExportRequestRow,
  type ExportsData,
} from '@/lib/reviewExports';
import { TEXTS } from '@/lib/texts';

const T = TEXTS.reviewExports;

const SELECT =
  'h-11 w-full min-w-0 rounded-md border bg-background px-3 text-base sm:h-9 sm:w-auto sm:text-sm';
const KINDS: ParticipationKind[] = ['exhibit', 'shop', 'stage'];
/** 出力の状態の色（StatusBadge） */
const TONE = {
  queued: 'pending',
  running: 'progress',
  done: 'success',
  failed: 'danger',
} as const;
/** 状態を読み直す間隔（ms） */
const POLL_MS = 2000;

/** 審査の出力（/review/exports）。スタッフと管理者が使う */
export function ReviewExports() {
  const data = useLoaderData<ExportsData>();
  const { years, edition, requirements } = data;
  const navigate = useNavigate();
  const [rows, setRows] = useState<ExportRequestRow[]>([]);
  const [listKind, setListKind] = useState<ParticipationKind>();
  const [tagKind, setTagKind] = useState<ParticipationKind>();
  const [busy, setBusy] = useState<string | null>(null);
  const [err, setErr] = useState('');

  // 作っている途中の出力は、状態を読み直して完成・失敗まで追う
  useEffect(() => {
    if (!rows.some(isPending)) return;
    const poll = async () => {
      const pending = rows.filter(isPending);
      const jobs = await Promise.all(pending.map((r) => exportApi.get(r.id).catch(() => null)));
      setRows((cur) =>
        cur.map((r) => {
          const i = pending.findIndex((p) => p.id === r.id);
          const job = i >= 0 ? jobs[i] : null;
          return job ? applyJob(r, job) : r;
        }),
      );
    };
    const t = setTimeout(() => void poll(), POLL_MS);
    return () => clearTimeout(t);
  }, [rows]);

  const fail = (e: unknown) => setErr(e instanceof Error ? e.message : String(e));

  /** 依頼を出して、一覧の先頭に足す */
  const run = (
    key: string,
    label: string,
    send: () => Promise<{ id: string; state: ExportRequestRow['state'] }>,
  ) => void submit(key, label, send);

  const submit = async (
    key: string,
    label: string,
    send: () => Promise<{ id: string; state: ExportRequestRow['state'] }>,
  ) => {
    setErr('');
    setBusy(key);
    try {
      const accepted = await send();
      setRows((cur) => [{ id: accepted.id, label, state: accepted.state }, ...cur]);
    } catch (e) {
      fail(e);
    } finally {
      setBusy(null);
    }
  };

  const yearId = edition ?? '';
  // CSV と ZIP は管理者だけ。ほかの人は PDF だけ（13-FR-29。サーバーでも確かめる）
  const isAdmin = data.me?.isAdmin === true;
  const changeYear = (id: string) => {
    void navigate(`/review/exports?edition=${encodeURIComponent(id)}`, { replace: true });
  };

  return (
    <Page width="wide">
      <PageHeader title={T.exportsTitle} note={T.exportsNote} />

      {years.length > 1 && (
        <div className="flex flex-col gap-1 text-sm sm:flex-row sm:items-center sm:gap-2">
          <label htmlFor="ex-year" className="font-medium">
            {T.editionLabel}
          </label>
          <select
            id="ex-year"
            className={SELECT}
            value={yearId}
            onChange={(e) => changeYear(e.target.value)}
          >
            {years.map((y) => (
              <option key={y.id} value={y.id}>
                {y.name}
              </option>
            ))}
          </select>
        </div>
      )}

      {!edition && <Empty>{T.noEditionYet}</Empty>}

      {edition && (
        <>
          {err && (
            <Notice kind="warning" title={T.exportRequestFailed}>
              {err}
            </Notice>
          )}

          <ExportCard
            title={TEXTS.review.exhibitorList}
            desc={isAdmin ? T.csvPdfExportDesc : T.pdfExportDesc}
          >
            <KindFilter id="ex-list-kind" value={listKind} onChange={setListKind} />
            <div className="grid grid-cols-1 gap-2 sm:flex sm:flex-wrap">
              {isAdmin && (
                <Button
                  variant="outline"
                  disabled={busy !== null}
                  onClick={() =>
                    run('ex-list-csv', EXPORT_LABELS['exhibitor-list'], () =>
                      exportApi.request({
                        kind: 'exhibitor-list',
                        fiscalYearId: edition,
                        participationKind: listKind,
                      }),
                    )
                  }
                >
                  {T.createCsvButton}
                </Button>
              )}
              <Button
                variant="outline"
                disabled={busy !== null}
                onClick={() =>
                  run('ex-list-pdf', EXPORT_LABELS['exhibitor-list-pdf'], () =>
                    exportApi.request({
                      kind: 'exhibitor-list-pdf',
                      fiscalYearId: edition,
                      participationKind: listKind,
                    }),
                  )
                }
              >
                {T.createPdfButton}
              </Button>
            </div>
          </ExportCard>

          <ExportCard title={TEXTS.review.nameTags} desc={T.filterByKindHint}>
            <KindFilter id="ex-tag-kind" value={tagKind} onChange={setTagKind} />
            <div className="grid grid-cols-1 gap-2 sm:flex sm:flex-wrap">
              <Button
                variant="outline"
                disabled={busy !== null}
                onClick={() =>
                  run('name-tags', EXPORT_LABELS['name-tags'], () =>
                    exportApi.request({
                      kind: 'name-tags',
                      fiscalYearId: edition,
                      participationKind: tagKind,
                    }),
                  )
                }
              >
                {T.createNameTagButton}
              </Button>
              <Button
                variant="outline"
                disabled={busy !== null}
                onClick={() =>
                  run('shop-signs', EXPORT_LABELS['shop-signs'], () =>
                    exportApi.request({
                      kind: 'shop-signs',
                      fiscalYearId: edition,
                      participationKind: tagKind,
                    }),
                  )
                }
              >
                {T.createShopSignButton}
              </Button>
            </div>
          </ExportCard>

          {isAdmin && (
            <ExportCard title={TEXTS.review.documentZip} desc={T.exportZipDesc}>
              {requirements.length === 0 ? (
                <p className="text-muted-foreground text-sm">{T.noRequirementsInEdition}</p>
              ) : (
                <ZipForm
                  requirements={requirements}
                  busy={busy !== null}
                  onRun={(requirementId, label, participationKind) =>
                    run('zip', label, () =>
                      exportApi.request({
                        kind: 'documents-zip',
                        fiscalYearId: edition,
                        requirementId,
                        participationKind,
                      }),
                    )
                  }
                />
              )}
            </ExportCard>
          )}

          <Section title={T.exportRequestList}>
            {rows.length === 0 ? (
              <p className="text-muted-foreground text-sm">{T.exportRequestsEmpty}</p>
            ) : (
              <ul className="divide-y rounded-md border">
                {rows.map((r) => (
                  <li
                    key={r.id}
                    className="flex flex-col gap-2 p-3 sm:flex-row sm:items-center sm:justify-between"
                  >
                    <div className="min-w-0 space-y-0.5">
                      <p className="font-medium">{r.label}</p>
                      <p className="text-muted-foreground truncate text-xs">
                        {r.name ?? exportStateLabel(r.state)}
                        {r.expiresAt &&
                          r.state === 'done' &&
                          T.exportExpiryLabel(mdhm(r.expiresAt))}
                        {r.error && T.exportErrorDetail(r.error)}
                      </p>
                    </div>
                    <div className="flex items-center gap-2">
                      <StatusBadge tone={TONE[r.state]}>{exportStateLabel(r.state)}</StatusBadge>
                      {r.state === 'done' && r.downloadUrl && (
                        <a
                          href={r.downloadUrl}
                          download
                          className="border-input hover:bg-accent inline-flex h-11 items-center rounded-md border px-4 text-sm sm:h-9"
                        >
                          {T.downloadExport}
                        </a>
                      )}
                    </div>
                  </li>
                ))}
              </ul>
            )}
          </Section>
        </>
      )}
    </Page>
  );
}

function KindFilter({
  id,
  value,
  onChange,
}: {
  id: string;
  value: ParticipationKind | undefined;
  onChange: (kind: ParticipationKind | undefined) => void;
}) {
  return (
    <div className="flex flex-col gap-1 text-sm sm:flex-row sm:items-center sm:gap-2">
      <label htmlFor={id} className="font-medium">
        {T.kindFilterLabel}
      </label>
      <select
        id={id}
        className={SELECT}
        value={value ?? ''}
        onChange={(e) => onChange((e.target.value || undefined) as ParticipationKind | undefined)}
      >
        <option value="">{T.kindAllOption}</option>
        {KINDS.map((k) => (
          <option key={k} value={k}>
            {kindLabel(k)}
          </option>
        ))}
      </select>
    </div>
  );
}

function ExportCard({
  title,
  desc,
  children,
}: {
  title: string;
  desc: string;
  children: ReactNode;
}) {
  return (
    <Section title={title}>
      <div className="space-y-3">
        <p className="text-muted-foreground text-sm">{desc}</p>
        {children}
      </div>
    </Section>
  );
}

function ZipForm({
  requirements,
  busy,
  onRun,
}: {
  requirements: ExportsData['requirements'];
  busy: boolean;
  onRun: (requirementId: string, label: string, kind?: ParticipationKind) => void;
}) {
  const [requirementId, setRequirementId] = useState(requirements[0]!.id);
  const [kind, setKind] = useState<ParticipationKind | ''>('');
  const name = requirements.find((r) => r.id === requirementId)?.name ?? '';
  return (
    <div className="space-y-3">
      <div className="flex flex-col gap-1 text-sm sm:flex-row sm:items-center sm:gap-2">
        <label htmlFor="ex-zip-req" className="font-medium">
          {T.requirementKindOption}
        </label>
        <select
          id="ex-zip-req"
          className={SELECT}
          value={requirementId}
          onChange={(e) => setRequirementId(e.target.value)}
        >
          {requirements.map((r) => (
            <option key={r.id} value={r.id}>
              {r.name}
            </option>
          ))}
        </select>
      </div>
      <div className="flex flex-col gap-1 text-sm sm:flex-row sm:items-center sm:gap-2">
        <label htmlFor="ex-zip-kind" className="font-medium">
          {T.kindFilterLabel}
        </label>
        <select
          id="ex-zip-kind"
          className={SELECT}
          value={kind}
          onChange={(e) => setKind(e.target.value as ParticipationKind | '')}
        >
          <option value="">{T.kindAllOption}</option>
          {KINDS.map((k) => (
            <option key={k} value={k}>
              {kindLabel(k)}
            </option>
          ))}
        </select>
      </div>
      <Button
        variant="outline"
        className="w-full sm:w-auto"
        disabled={busy || !requirementId}
        onClick={() =>
          onRun(requirementId, `${EXPORT_LABELS['documents-zip']}（${name}）`, kind || undefined)
        }
      >
        {T.createZipButton}
      </Button>
    </div>
  );
}
