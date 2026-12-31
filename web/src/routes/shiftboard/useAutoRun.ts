import { useCallback, useEffect, useState } from 'react';
import { toast } from '@kosensai/ui';
import { assignApi, type AssignRun, type RunMode } from '../../api';
import { useAction } from '@/lib/useAction';
import { TEXTS } from '@/lib/texts';

/** 自動割り当ての計算時間の上限（秒）。管理者が選ぶ根拠がないので固定にする */
const RUN_LIMIT_SECONDS = 60;

/** 部門の自動割り当ての状況と案。計算中もほかの操作を続けられるよう、パネルを閉じても見に行く */
export function useAutoRun(
  departmentId: number,
  commit: <T>(fn: () => Promise<T>) => Promise<T | null>,
) {
  const [state, setState] = useState<{ departmentId: number; run: AssignRun | null } | null>(null);
  const [now, setNow] = useState(() => Date.now());
  const { run: act, pending, error, clearError } = useAction();
  const run = state?.departmentId === departmentId ? state.run : null;
  const running = run?.status === 'running';

  const refresh = useCallback(async () => {
    const latest = await assignApi.latestRun(departmentId);
    setState({ departmentId, run: latest });
    return latest;
  }, [departmentId]);
  useEffect(() => {
    // 取れなくても、案を作るときに分かる
    void refresh().catch(() => undefined);
  }, [refresh]);
  useEffect(() => {
    if (!running) return;
    const timer = setInterval(() => {
      setNow(Date.now());
      void refresh()
        .then((r) => {
          if (r?.status === 'done') toast.success(TEXTS.shiftboardUseAutoRun.proposalReady);
        })
        .catch(() => undefined); // 一時的な通信の失敗は、次の確認で取り直す
    }, 1000);
    return () => clearInterval(timer);
  }, [running, refresh]);

  const start = (options: { mode: RunMode; balanceHours: boolean }) =>
    act(() => assignApi.run({ ...options, departmentId, timeLimitSeconds: RUN_LIMIT_SECONDS }), {
      onSuccess: (r) => {
        setNow(Date.now());
        setState({ departmentId, run: r });
      },
    });
  const apply = async () => {
    if (!run) return;
    const done = await commit(() => assignApi.applyRun(run.id));
    if (done) toast.success(TEXTS.shiftboardUseAutoRun.proposalApplied);
    await refresh().catch(() => undefined);
  };
  const discard = async () => {
    if (!run) return;
    await act(() => assignApi.discardRun(run.id));
    clearError();
    await refresh().catch(() => undefined);
  };
  return { run, now, pending, error, start, apply, discard };
}
export type AutoRun = ReturnType<typeof useAutoRun>;
