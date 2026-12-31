import { useCallback, useEffect, useRef, useState } from 'react';
import { toast } from '@kosensai/ui';
import { assignApi, slotApi, type BoardData, type Post, type Slot } from '../api';
import { applyOp, inverse, type BoardOp } from './boardOps';
import { postDepartments } from './shiftBoard';

export type BoardState = BoardData & { slots: Slot[] };

/**
 * シフト表の内容と操作。操作はすぐ画面に反映し、サーバーへは1つずつ順に送る。
 * 送るときは部門の版を付ける（22-FR-75）。断られたら、残りの操作を捨てて最新の内容に戻す。
 */
export function useBoardState(loaded: BoardState, posts: Post[], departmentId: number) {
  const [state, setState] = useState(loaded);
  const [history, setHistory] = useState<{ op: BoardOp; departmentId: number }[]>([]);
  const [sending, setSending] = useState(0);
  // 合同の持ち場の操作は、ほかの部門の版も変える。変わった版は捨て、次に使うときに取り直す
  const versions = useRef(loaded.versions);
  const queue = useRef(Promise.resolve());
  const waiting = useRef(0);
  const epoch = useRef(0);

  const reset = useCallback((next: BoardState) => {
    epoch.current += 1;
    versions.current = next.versions;
    setState(next);
    setHistory([]);
  }, []);
  useEffect(() => reset(loaded), [loaded, reset]);

  const reload = useCallback(async () => {
    const [board, slots] = await Promise.all([assignApi.board(), slotApi.list()]);
    reset({ ...board, slots });
  }, [reset]);

  const versionOf = async (id: number) => {
    versions.current[id] ??= (await assignApi.board()).versions[id] ?? '';
    return versions.current[id];
  };
  /** 前の操作を待ってから送る。失敗したら、後ろの操作も取り消す */
  const enqueue = useCallback(
    <T>(task: () => Promise<T>): Promise<T | null> => {
      const mine = epoch.current;
      waiting.current += 1;
      setSending(waiting.current);
      const result = queue.current.then(async () => {
        if (epoch.current !== mine) return null;
        try {
          return await task();
        } catch (e) {
          toast.error(e instanceof Error ? e.message : String(e));
          await reload().catch(() => undefined);
          return null;
        }
      });
      queue.current = result.then(() => {
        waiting.current -= 1;
        setSending(waiting.current);
      });
      return result;
    },
    [reload],
  );

  /** 操作で版が変わる部門の版を捨てる */
  const forget = (op: BoardOp) => {
    const ids =
      op.kind === 'slot' ? [op.after.id] : op.kind === 'move' ? [op.from, op.to] : [op.slotId];
    const next = { ...versions.current };
    for (const slot of state.slots.filter((s) => ids.includes(s.id))) {
      const post = posts.find((p) => p.id === slot.postId);
      for (const id of post ? postDepartments(post) : [slot.departmentId]) delete next[id];
    }
    versions.current = next;
  };
  const send = async (op: BoardOp, dept: number) => {
    if (op.kind === 'slot') {
      const { startsAt, endsAt, minPeople, maxPeople } = op.after;
      await slotApi.update(op.after.id, { startsAt, endsAt, minPeople, maxPeople });
      forget(op);
      return;
    }
    const version = await versionOf(dept);
    const { userId } = op;
    const res =
      op.kind === 'remove'
        ? await assignApi.remove(userId, op.slotId, version)
        : await assignApi.add(
            op.kind === 'move'
              ? { userId, slotId: op.to, fromSlotId: op.from }
              : { userId, slotId: op.slotId },
            version,
          );
    forget(op);
    versions.current[dept] = res.version;
  };

  const run = (op: BoardOp) => {
    setState((s) => applyOp(s, op));
    setHistory((h) => [...h, { op, departmentId }]);
    void enqueue(() => send(op, departmentId));
  };
  const undo = () => {
    const last = history.at(-1);
    if (!last) return;
    const op = inverse(last.op);
    setHistory((h) => h.slice(0, -1));
    setState((s) => applyOp(s, op));
    void enqueue(() => send(op, last.departmentId));
  };
  /** 送り終えた内容に対する操作（公開・案の適用）。終わったら取り直す。失敗は null */
  const commit = <T>(fn: (version: string) => Promise<T>) =>
    enqueue(async () => {
      const result = await fn(await versionOf(departmentId));
      await reload();
      return result;
    });

  return { state, run, undo, canUndo: history.length > 0, sending: sending > 0, commit, reload };
}
