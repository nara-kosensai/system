import { vi } from 'vitest';

/** 画面のテスト用の fetch（URL と メソッドで応答を決める）。呼び出しは calls に残る */
export type Route = {
  method: string;
  path: RegExp;
  respond: (req: { url: URL; body: unknown; headers: Headers }) => Response | Promise<Response>;
};

export function json(body: unknown, status = 200): Response {
  return new Response(body === undefined ? null : JSON.stringify(body), {
    status,
    headers: body === undefined ? undefined : { 'Content-Type': 'application/json' },
  });
}

export function problem(status: number, type: string, title = 'error'): Response {
  return new Response(
    JSON.stringify({ type: `https://example.test/problems/${type}`, title, status }),
    {
      status,
      headers: { 'Content-Type': 'application/problem+json' },
    },
  );
}

export function installFetch(routes: Route[]) {
  const calls: { method: string; url: string; body: unknown; idHeader?: string }[] = [];
  const fn = vi.fn(async (input: Request | string | URL, init?: RequestInit) => {
    const req = input instanceof Request ? input : new Request(String(input), init);
    const url = new URL(req.url);
    const text = req.method === 'GET' || req.method === 'HEAD' ? '' : await req.text();
    const body = text ? (JSON.parse(text) as unknown) : undefined;
    calls.push({
      method: req.method,
      url: url.pathname + url.search,
      body,
      idHeader: req.headers.get('If-Match') ?? undefined,
    });
    const route = routes.find((r) => r.method === req.method && r.path.test(url.pathname));
    if (!route) return json({ type: 'x/not-found', title: 'no route', status: 404 }, 404);
    return route.respond({ url, body, headers: req.headers });
  });
  vi.stubGlobal('fetch', fn);
  return { calls, fn };
}
