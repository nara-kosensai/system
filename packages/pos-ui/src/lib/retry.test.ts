import { describe, expect, it, vi } from 'vitest';
import { retryOnNetworkError } from './retry';

const isNet = (e: unknown) => e instanceof TypeError;

describe('retryOnNetworkError', () => {
  it('通信エラーのときだけ、同じ操作をやり直す', async () => {
    const run = vi
      .fn<() => Promise<string>>()
      .mockRejectedValueOnce(new TypeError('Failed to fetch'))
      .mockResolvedValueOnce('ok');
    await expect(retryOnNetworkError(run, { delayMs: 0, isNetworkError: isNet })).resolves.toBe(
      'ok',
    );
    expect(run).toHaveBeenCalledTimes(2);
  });

  it('サーバーの応答（通信エラーでない）はやり直さない', async () => {
    const run = vi.fn<() => Promise<string>>().mockRejectedValue(new Error('409'));
    await expect(retryOnNetworkError(run, { delayMs: 0, isNetworkError: isNet })).rejects.toThrow(
      '409',
    );
    expect(run).toHaveBeenCalledTimes(1);
  });
});
