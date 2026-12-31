import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { ConflictError, DraftSaver } from './draftSaver';

type D = { v: string };

/** 送信の結果を、呼び出し側で決められる送信器 */
function fakeSend() {
  const calls: Array<{
    data: D;
    version: number;
    resolve: (v: number) => void;
    reject: (e: unknown) => void;
  }> = [];
  const send = vi.fn(
    (data: D, version: number) =>
      new Promise<number>((resolve, reject) => calls.push({ data, version, resolve, reject })),
  );
  return { send, calls };
}

describe('DraftSaver（自動保存の順番）', () => {
  beforeEach(() => vi.useFakeTimers());
  afterEach(() => vi.useRealTimers());

  it('入力が止まって1秒で送る（それまでは送らない）', () => {
    const { send, calls } = fakeSend();
    const s = new DraftSaver<D>({ initial: { v: '' }, version: 3, send });
    s.change({ v: 'a' });
    vi.advanceTimersByTime(900);
    expect(send).not.toHaveBeenCalled();
    s.change({ v: 'ab' });
    vi.advanceTimersByTime(900);
    expect(send).not.toHaveBeenCalled();
    vi.advanceTimersByTime(100);
    expect(send).toHaveBeenCalledTimes(1);
    expect(calls[0]!.data).toEqual({ v: 'ab' });
    expect(calls[0]!.version).toBe(3);
  });

  it('送っている間の変更は、送り終えてから、まとめて次に送る（同時に1つ）', async () => {
    const { send, calls } = fakeSend();
    const s = new DraftSaver<D>({ initial: { v: '' }, version: 1, send });
    s.change({ v: 'a' });
    vi.advanceTimersByTime(1000);
    s.change({ v: 'ab' });
    s.change({ v: 'abc' });
    vi.advanceTimersByTime(5000);
    expect(send).toHaveBeenCalledTimes(1); // 送信中は次を送らない
    calls[0]!.resolve(2);
    await vi.waitFor(() => expect(s.getState().status).toBe('dirty'));
    vi.advanceTimersByTime(1000);
    expect(send).toHaveBeenCalledTimes(2);
    expect(calls[1]!.data).toEqual({ v: 'abc' }); // まとめて最新の内容
    expect(calls[1]!.version).toBe(2); // 直前の応答の版を使う
  });

  it('412 は conflict になり、自動では送らない', async () => {
    const { send, calls } = fakeSend();
    const s = new DraftSaver<D>({ initial: { v: '' }, version: 1, send });
    s.change({ v: 'a' });
    vi.advanceTimersByTime(1000);
    calls[0]!.reject(new ConflictError());
    await vi.waitFor(() => expect(s.getState().status).toBe('conflict'));
    s.change({ v: 'b' });
    vi.advanceTimersByTime(5000);
    expect(send).toHaveBeenCalledTimes(1);
    expect(s.getState().status).toBe('conflict');
  });

  it('相手の内容を読込と、手元の変更は捨てて相手の内容を入れる', async () => {
    const { send, calls } = fakeSend();
    const s = new DraftSaver<D>({ initial: { v: '' }, version: 1, send });
    s.change({ v: 'mine' });
    vi.advanceTimersByTime(1000);
    calls[0]!.reject(new ConflictError());
    await vi.waitFor(() => expect(s.getState().status).toBe('conflict'));
    s.loadServer({ v: 'theirs' }, 7);
    expect(s.getState()).toMatchObject({ data: { v: 'theirs' }, version: 7, status: 'saved' });
    vi.advanceTimersByTime(5000);
    expect(send).toHaveBeenCalledTimes(1);
  });

  it('自分の内容で上書きすると、新しい版で送り直す', async () => {
    const { send, calls } = fakeSend();
    const s = new DraftSaver<D>({ initial: { v: '' }, version: 1, send });
    s.change({ v: 'mine' });
    vi.advanceTimersByTime(1000);
    calls[0]!.reject(new ConflictError());
    await vi.waitFor(() => expect(s.getState().status).toBe('conflict'));
    s.overwriteWith(9);
    expect(send).toHaveBeenCalledTimes(2);
    expect(calls[1]).toMatchObject({ version: 9, data: { v: 'mine' } });
  });

  it('失敗は failed。やり直すと、同じ内容を送る。flush は失敗で false', async () => {
    const { send, calls } = fakeSend();
    const s = new DraftSaver<D>({ initial: { v: '' }, version: 1, send });
    s.change({ v: 'a' });
    const done = s.flush();
    calls[0]!.reject(new Error('network'));
    await expect(done).resolves.toBe(false);
    expect(s.getState().status).toBe('failed');
    expect(s.unsaved).toBe(true);
    s.retry();
    expect(calls[1]!.data).toEqual({ v: 'a' });
    calls[1]!.resolve(2);
    await vi.waitFor(() => expect(s.getState().status).toBe('saved'));
    expect(s.unsaved).toBe(false);
  });

  it('flush は、送っている途中の変更も含めて全部送り終えてから true を返す', async () => {
    const { send, calls } = fakeSend();
    const s = new DraftSaver<D>({ initial: { v: '' }, version: 1, send });
    s.change({ v: 'a' });
    vi.advanceTimersByTime(1000);
    s.change({ v: 'ab' });
    const done = s.flush();
    calls[0]!.resolve(2);
    await vi.waitFor(() => expect(send).toHaveBeenCalledTimes(2));
    expect(calls[1]!.data).toEqual({ v: 'ab' });
    calls[1]!.resolve(3);
    await expect(done).resolves.toBe(true);
  });

  it('変更がなければ flush はすぐ true', async () => {
    const { send } = fakeSend();
    const s = new DraftSaver<D>({ initial: { v: '' }, version: 1, send });
    await expect(s.flush()).resolves.toBe(true);
    expect(send).not.toHaveBeenCalled();
  });

  it('conflict の間の入力は、版の食い違いを消さない', async () => {
    const { send, calls } = fakeSend();
    const s = new DraftSaver<D>({ initial: { v: '' }, version: 1, send });
    s.change({ v: 'a' });
    vi.advanceTimersByTime(1000);
    calls[0]!.reject(new ConflictError());
    await vi.waitFor(() => expect(s.getState().status).toBe('conflict'));
    s.change({ v: 'b' });
    expect(s.getState().status).toBe('conflict');
  });
});
