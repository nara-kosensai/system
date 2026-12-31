import { TEXTS } from '@/lib/texts';
import { Button } from '@kosensai/ui';
import { ErrorAlert } from '@/components/Page';
import { ProblemError } from '@/lib/auth';
import { fetchSubmissionPdf, saveBlob } from '@/lib/submissions';
import { useAction } from '@/lib/useAction';

const T = TEXTS.formsPdfButton;

/** PDF を作れなかった理由（サーバーの英語の文は出さず、次にすることを書く） */
const messageOf = (e: unknown): string =>
  e instanceof ProblemError && e.problem === 'pdf-unavailable'
    ? TEXTS.pdfButton.notConfigured
    : TEXTS.formFields.pdfFailed;

/** 提出した最新の版を、様式の版面の PDF で保存する（13-FR-28）。提出した版がないときは置かない */
export function PdfButton({ submissionId }: { submissionId: string }) {
  const action = useAction();
  const save = () =>
    action.run(async () => {
      try {
        const { blob, name } = await fetchSubmissionPdf(submissionId);
        saveBlob(name, blob);
      } catch (e) {
        throw new Error(messageOf(e), { cause: e });
      }
    });
  return (
    <div className="space-y-2">
      <Button
        variant="outline"
        className="h-11 w-full sm:w-auto"
        disabled={action.pending}
        onClick={() => void save()}
      >
        {action.pending ? T.creatingPdf : TEXTS.pdfButton.save}
      </Button>
      {action.error && <ErrorAlert>{action.error}</ErrorAlert>}
    </div>
  );
}
