import { useCallback, useEffect, useRef, useState } from 'react';

export type Loaded<T> = {
  data: T | undefined;
  error: unknown;
  loading: boolean;
  reload: () => void;
  setData: (next: T | ((prev: T | undefined) => T)) => void;
};

/**
 * 画面の読み込み。key が変わるか reload を呼ぶと取り直す。取り直している間も前の値を出す（画面が点滅しない）。
 */
export function useLoad<T>(load: () => Promise<T>, key: string): Loaded<T> {
  const [state, setState] = useState<{ data: T | undefined; error: unknown; loading: boolean }>({
    data: undefined,
    error: undefined,
    loading: true,
  });
  const [tick, setTick] = useState(0);
  const loadRef = useRef(load);
  useEffect(() => {
    loadRef.current = load;
  });

  useEffect(() => {
    let alive = true;
    setState((s) => ({ ...s, loading: true }));
    loadRef.current().then(
      (data) => {
        if (alive) setState({ data, error: undefined, loading: false });
      },
      (error: unknown) => {
        if (alive) setState((s) => ({ ...s, error, loading: false }));
      },
    );
    return () => {
      alive = false;
    };
  }, [key, tick]);

  const reload = useCallback(() => setTick((t) => t + 1), []);
  const setData = useCallback(
    (next: T | ((prev: T | undefined) => T)) =>
      setState((s) => ({
        data: typeof next === 'function' ? (next as (prev: T | undefined) => T)(s.data) : next,
        error: undefined,
        loading: s.loading,
      })),
    [],
  );
  return { data: state.data, error: state.error, loading: state.loading, reload, setData };
}
