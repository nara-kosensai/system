import { useLoaderData, useParams, useRevalidator } from 'react-router';
import { Button, StatusBadge } from '@kosensai/ui';
import { AttachmentList } from '@/components/FilePreview';
import { Empty, ErrorAlert, Page, PageHeader } from '@/components/Page';
import { mdhm } from '@/lib/datetime';
import { ProblemError } from '@/lib/auth';
import {
  materialApi,
  needsConfirm,
  type ParticipationMaterial,
  type ParticipationMaterials,
} from '@/lib/materials';
import { TEXTS } from '@/lib/texts';
import { useAction } from '@/lib/useAction';

const T = TEXTS.materials;

/** 団体から見える資料（SPEC-25）。確認が要るものが先（API の順のまま） */
export function OrgMaterials() {
  const { items, canConfirm } = useLoaderData<ParticipationMaterials>();
  const { participationId = '' } = useParams();
  return (
    <Page width="mid">
      <PageHeader
        title={T.title}
        refresh
        back={{ to: `/orgs/${participationId}`, label: TEXTS.orgsMaterials.overviewBackLabel }}
      />
      {items.length === 0 ? (
        <Empty>{T.empty}</Empty>
      ) : (
        <ul className="space-y-3">
          {items.map((m) => (
            <MaterialCard
              key={m.id}
              material={m}
              participationId={participationId}
              canConfirm={canConfirm}
            />
          ))}
        </ul>
      )}
    </Page>
  );
}

function MaterialCard({
  material: m,
  participationId,
  canConfirm,
}: {
  material: ParticipationMaterial;
  participationId: string;
  canConfirm: boolean;
}) {
  const { revalidate } = useRevalidator();
  const { run, pending, error } = useAction();

  const confirm = () =>
    void run(
      async () => {
        try {
          await materialApi.confirm(participationId, m.id, m.version);
        } catch (e) {
          // 読んでいる間に差し替わった。新しい版を出して、読み直してもらう
          if (e instanceof ProblemError && e.status === 409) {
            void revalidate();
            throw new Error(T.replacedWhileReading, { cause: e });
          }
          throw e;
        }
      },
      { success: T.confirmedToast, onSuccess: () => void revalidate() },
    );

  return (
    <li className="bg-card space-y-3 rounded-lg border p-3">
      <div className="space-y-1">
        <h2 className="text-base font-bold break-words">{m.title}</h2>
        <div className="flex flex-wrap items-center gap-2">
          <span className="text-muted-foreground text-xs">{mdhm(m.updatedAt)}</span>
          {m.version > 1 && (
            <span className="text-muted-foreground text-xs">{T.version(m.version)}</span>
          )}
          {m.askConfirm && (
            <StatusBadge tone={m.confirmedAt ? 'success' : 'attention'}>
              {m.confirmedAt ? T.confirmed : T.unconfirmed}
            </StatusBadge>
          )}
        </div>
        {m.description && (
          <p className="text-sm break-words whitespace-pre-wrap">{m.description}</p>
        )}
      </div>
      <AttachmentList attachments={[m.file]} />
      {error && <ErrorAlert>{error}</ErrorAlert>}
      {canConfirm && needsConfirm(m) && (
        <Button className="h-11 w-full sm:h-9 sm:w-auto" disabled={pending} onClick={confirm}>
          {T.confirm}
        </Button>
      )}
    </li>
  );
}
