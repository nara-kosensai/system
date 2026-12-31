import { useState } from 'react';
import { activationApi, type ActivationData, type ActivationMode } from '../api';
import { ActivationBadge, ReserveDialog } from '@/components/activation';
import { useConfirm } from '@/components/ConfirmDialog';
import { ErrorAlert } from '@/components/Page';
import { Button } from '@kosensai/ui';
import { useAction } from '@/lib/useAction';
import { TEXTS } from '@/lib/texts';

const T = TEXTS.userActivation;

/**
 * ユーザー1人のアクティベート（ユーザーの編集画面だけに置く）。今すぐ・日時を予約・解除。
 * 登録した人は最初から有効で、ふだんは触らないので、「詳細設定」に畳んでおく。管理者・幹部は常に有効なので、操作はない。
 */
export function UserActivation({
  userId,
  name,
  state,
  onChanged,
}: {
  userId: number;
  name: string;
  state: ActivationData['users'][number] | undefined;
  onChanged: () => void;
}) {
  const { run, pending, error, clearError } = useAction();
  const confirm = useConfirm();
  const [reserving, setReserving] = useState(false);
  const set = (m: ActivationMode, success: string) =>
    run(() => activationApi.set('users', [userId], m), {
      success,
      onSuccess: () => {
        setReserving(false);
        onChanged();
      },
    });
  async function stop() {
    const ok = await confirm({
      title: TEXTS.activation.releaseTitle(name),
      description: TEXTS.activation.releaseNote,
      confirmLabel: TEXTS.common.release,
      destructive: true,
    });
    if (ok) await set({ mode: 'off' }, T.cancelledToast);
  }
  if (!state) return null;
  return (
    <details className="rounded-lg border p-3">
      <summary className="cursor-pointer text-sm font-medium">{TEXTS.activation.advanced}</summary>
      <section className="space-y-2 pt-3" aria-label={TEXTS.activation.activate}>
        <div className="flex items-center justify-between gap-2">
          <h3 className="text-sm font-medium">{TEXTS.activation.activate}</h3>
          <ActivationBadge row={state} />
        </div>
        {state.via !== 'admin' && state.via !== 'manager' && (
          <>
            {error && !reserving && <ErrorAlert>{error}</ErrorAlert>}
            <div className="grid grid-cols-3 gap-2">
              <Button
                type="button"
                className="h-11 sm:h-9"
                disabled={pending}
                onClick={() => void set({ mode: 'now' }, T.activatedToast)}
              >
                {TEXTS.activation.now}
              </Button>
              <Button
                type="button"
                variant="outline"
                className="h-11 sm:h-9"
                disabled={pending}
                onClick={() => {
                  clearError();
                  setReserving(true);
                }}
              >
                {TEXTS.activation.scheduleAt}
              </Button>
              <Button
                type="button"
                variant="outline"
                className="text-destructive h-11 sm:h-9"
                disabled={pending || state.activatedAt === null}
                onClick={() => void stop()}
              >
                {TEXTS.common.release}
              </Button>
            </div>
          </>
        )}
        <ReserveDialog
          open={reserving}
          title={T.reserveActivationAria(name)}
          pending={pending}
          error={error}
          onClose={() => setReserving(false)}
          onSubmit={(at) => void set({ mode: 'at', at }, T.reservedToast)}
        />
      </section>
    </details>
  );
}
