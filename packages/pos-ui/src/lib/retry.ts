/**
 * 通信が切れたとき（fetch が投げたとき）だけ、同じ操作をやり直す。
 * 注文は同じ ID で送り直すので、サーバーで二重にならない（21-FR-25）。
 * サーバーからの応答（409 など）はやり直さない。
 */
export async function retryOnNetworkError<T>(
  run: () => Promise<T>,
  options: { attempts?: number; delayMs?: number; isNetworkError: (e: unknown) => boolean },
): Promise<T> {
  const attempts = options.attempts ?? 3;
  const delayMs = options.delayMs ?? 800;
  let lastError: unknown;
  for (let i = 0; i < attempts; i++) {
    try {
      return await run();
    } catch (e) {
      lastError = e;
      if (!options.isNetworkError(e) || i === attempts - 1) break;
      await new Promise((resolve) => setTimeout(resolve, delayMs * (i + 1)));
    }
  }
  throw lastError;
}
