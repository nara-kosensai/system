// @vitest-environment jsdom
import { describe, expect, it } from 'vitest';
import type { AvailabilityData } from '../api';
import { inboxLink, type InboxItem } from './inbox';
import { buildTodos } from './todos';

describe('受信箱のリンク', () => {
  it('画面のある URL は、アプリの中の移動にする', () => {
    expect(inboxLink('/staff/map?post=5')).toEqual({ href: '/staff/map?post=5', kind: 'app' });
    expect(inboxLink('/shifts')).toEqual({ href: '/shifts', kind: 'app' });
    expect(inboxLink(`${window.location.origin}/admin`)?.href).toBe('/admin');
  });
  it('出力のファイルと、別のサイト（POS など）は別に開く', () => {
    expect(inboxLink('/api/v1/exports/1')?.kind).toBe('document');
    expect(inboxLink('https://pos.example.test/shops/1')?.kind).toBe('document');
  });
  it('提出の通知は審査の画面へ（段の担当の「やること」）', () => {
    expect(inboxLink('/submissions/s1')).toEqual({ href: '/review/submissions/s1', kind: 'app' });
  });
  it('まだ画面のない行き先と、http(s) 以外はリンクにしない', () => {
    for (const l of ['', '/api/v1/me', 'javascript:alert(1)']) expect(inboxLink(l)).toBeNull();
  });
});

const item = (over: Partial<InboxItem>): InboxItem => ({
  id: 'i1',
  kind: 'todo',
  title: '書類の提出',
  body: '',
  link: '/requirements/1',
  priority: 0,
  source: 'documents',
  createdAt: '2026-10-01T00:00:00Z',
  read: false,
  done: false,
  ...over,
});
const availability = (over: Partial<AvailabilityData> = {}): AvailabilityData => ({
  period: { opensAt: null, closesAt: null },
  open: true,
  days: [],
  departments: [
    { id: 1, name: 'A', open: true, opensAt: null, closesAt: '2026-10-20T00:00:00Z', days: [] },
    { id: 2, name: 'B', open: true, opensAt: null, closesAt: '2026-10-10T00:00:00Z', days: [] },
  ],
  slots: [],
  submittedAt: null,
  entries: [],
  ...over,
});
const secret = { loginId: 'a', password: 'b', closesAt: null, viewedAt: null };

describe('やること', () => {
  it('全部の機能の分を、期限の近い順に並べる。期限なしは最後', () => {
    const todos = buildTodos({
      availability: availability(),
      buddycom: secret,
      inbox: [item({ dueAt: '2026-10-15T00:00:00Z' }), item({ id: 'n', kind: 'notice' })],
    });
    expect(todos.map((t) => t.key)).toEqual(['availability', 'i1', 'buddycom']);
    expect(todos[0]!.dueAt).toBe('2026-10-10T00:00:00Z');
    expect(todos[1]!.link).toBeNull();
  });
  it('済んだもの・受付していないものは出さない', () => {
    const done = { ...secret, viewedAt: '2026-10-01T00:00:00Z' };
    const base = { buddycom: done, inbox: [item({ done: true })] };
    for (const a of [
      availability({ submittedAt: '2026-10-01T00:00:00Z' }),
      availability({ open: false }),
      availability({ departments: [] }),
    ])
      expect(buildTodos({ availability: a, ...base })).toEqual([]);
  });
  it('団体の行き先は、団体の画面の URL に直す', () => {
    expect(inboxLink('/participations/p1')).toEqual({ href: '/orgs/p1', kind: 'app' });
    expect(inboxLink('/requirements/r2?participation=p1')).toEqual({
      href: '/orgs/p1/submissions/r2',
      kind: 'app',
    });
    expect(inboxLink('/requirements/r2')).toBeNull();
  });
});
