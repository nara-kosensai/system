// @vitest-environment jsdom
import { beforeEach, describe, expect, it } from 'vitest';
import { clearSnapshots } from './offline';
import {
  SYSTEM_SETTINGS,
  WORKSPACES,
  activeWorkspace,
  currentItem,
  entryOf,
  orgWorkspace,
  reviewWorkspaceFor,
  rememberPlace,
  tabsOf,
  workspaceOf,
  workspacesFor,
} from './workspaces';

const ws = (id: string) => WORKSPACES.find((w) => w.id === id)!;
const admin = workspacesFor({ isAdmin: true });
const org = { id: 'p1', name: '模擬店A', kind: 'shop' };
const orgs = [org, { id: 'p2', name: '展示B', kind: 'exhibit' }];

beforeEach(() => localStorage.clear());

describe('ワークスペース', () => {
  it('URL の先頭で決まる。共通の画面と、似た名前の URL は当てはまらない', () => {
    expect(workspaceOf('/staff/map')?.id).toBe('staff');
    expect(workspaceOf('/admin')?.id).toBe('admin');
    expect(workspaceOf('/')).toBeNull();
    expect(workspaceOf('/staffing')).toBeNull();
  });

  it('一般の人はスタッフだけ、管理者は固定の順で全部。団体は参加ごとに、管理の前', () => {
    expect(workspacesFor({ isAdmin: false }).map((w) => w.id)).toEqual(['staff']);
    expect(admin.map((w) => w.id)).toEqual(['staff', 'stage', 'review', 'accounting', 'admin']);
    expect(workspacesFor({ isAdmin: true }, orgs).map((w) => w.id)).toEqual([
      'staff',
      'stage',
      'org:p1',
      'org:p2',
      'review',
      'accounting',
      'admin',
    ]);
  });

  it('旧 users の行がない人は、団体だけ（スタッフの画面は使えない）', () => {
    expect(workspacesFor({ isAdmin: false, legacy: false }, orgs).map((w) => w.id)).toEqual([
      'org:p1',
      'org:p2',
    ]);
  });

  it('団体の URL は参加ごとのワークスペース。名前は参加の名前、模擬店だけ POS を出す', () => {
    expect(workspaceOf('/orgs/p1/submissions/r9', orgs)?.id).toBe('org:p1');
    expect(workspaceOf('/orgs/p1', orgs)?.label).toBe('模擬店A');
    expect(workspaceOf('/orgs/p1', orgs)?.pos).toBe(true);
    expect(workspaceOf('/orgs/p2', orgs)?.pos).toBe(false);
    // 一覧に出ていない参加（管理者が URL で開いた）は、名前のない団体として扱う
    expect(workspaceOf('/orgs/zz', orgs)?.label).toBe('団体');
    expect(workspaceOf('/orgs')).toBeNull();
  });

  it('すべての項目の URL が、そのワークスペースの中にあり、自分自身を今の画面と判定する', () => {
    const all = [...WORKSPACES, ...orgs.map((o) => orgWorkspace(o))];
    for (const w of all)
      for (const i of w.groups.flatMap((g) => g.items)) {
        expect(workspaceOf(i.to, orgs)).toEqual(w);
        expect(currentItem(w, i.to)).toBe(i);
      }
  });

  it('団体の下部タブは、概要・フォーム・資料の3つ（構成員は「その他」）', () => {
    expect(tabsOf(orgWorkspace(org)).map((t) => t.label)).toEqual(['概要', 'フォーム', '資料']);
  });

  it('いちばん長く一致する項目を選ぶ。ダッシュボードは下の階層を含めない', () => {
    expect(currentItem(ws('admin'), '/admin/people/12')?.label).toBe('ユーザー');
    expect(currentItem(ws('admin'), '/admin/unknown')).toBeNull();
    // 審査の担当者は年度の準備へ移った（メニューには出さない）ので、フォームの下の URL のまま
    expect(currentItem(ws('admin'), '/admin/forms/new')?.label).toBe('フォーム');
    expect(currentItem(ws('admin'), '/admin/forms/r9/results')?.label).toBe('フォーム');
    expect(currentItem(ws('admin'), '/admin/forms/roles')?.label).toBe('フォーム');
  });

  it('システム設定に移した画面は、元の URL のまま「システム設定」の項目として開く', () => {
    for (const s of SYSTEM_SETTINGS) {
      expect(currentItem(ws('admin'), s.to)?.to).toBe('/admin/settings');
      expect(ws('admin').groups.flatMap((g) => g.items.map((i) => i.to))).not.toContain(s.to);
    }
    // 年度と会期は年度の準備へ移った（システム設定には出さない）
    expect(currentItem(ws('admin'), '/admin/editions/y1')?.to).toBeUndefined();
    // 年度の準備の画面から開く（メニューには出さない）
    expect(currentItem(ws('admin'), '/admin/year')?.to).toBe('/admin/year');
  });

  it('スマホの下部タブは最大3つ', () => {
    expect(tabsOf(ws('staff')).map((t) => t.label)).toEqual(['シフト', 'マップ', '模擬店・展示']);
    expect(tabsOf(ws('admin')).map((t) => t.label)).toEqual(['団体', 'ユーザー', 'シフト']);
  });
});

describe('最後に使った画面', () => {
  it('詳細の画面は、その一覧を覚える', () => {
    rememberPlace('/admin/people/12');
    expect(entryOf(ws('admin'))).toBe('/admin/people');
    expect(entryOf(ws('staff'))).toBe('/staff/shifts');
  });

  it('共通の画面では、最後に使ったワークスペースのまま。使えなければ最初のもの', () => {
    rememberPlace('/admin/votes');
    expect(activeWorkspace(null, admin).id).toBe('admin');
    expect(activeWorkspace(null, workspacesFor({ isAdmin: false })).id).toBe('staff');
    expect(activeWorkspace(workspaceOf('/admin'), workspacesFor({ isAdmin: false })).id).toBe(
      'staff',
    );
  });

  it('団体は参加ごとに覚える', () => {
    rememberPlace('/orgs/p1/submissions/r9', orgs);
    rememberPlace('/orgs/p2/members', orgs);
    expect(entryOf(orgWorkspace(org))).toBe('/orgs/p1/submissions');
    expect(entryOf(orgWorkspace(orgs[1]!))).toBe('/orgs/p2/members');
    expect(entryOf(orgWorkspace({ id: 'p3', name: '未確認' }))).toBe('/orgs/p3');
  });

  it('覚えた URL がメニューになければ、最初の画面を開く', () => {
    localStorage.setItem('hr:nav:admin', '/admin/gone');
    expect(entryOf(ws('admin'))).toBe('/admin');
  });

  it('ログアウト・利用者の交代で消える', () => {
    rememberPlace('/admin/votes');
    clearSnapshots();
    expect(Object.keys(localStorage)).toEqual([]);
  });
});

describe('審査のワークスペース', () => {
  it('審査者には審査待ち、スタッフには状況だけ。どちらでもなければ出さない', () => {
    expect(reviewWorkspaceFor({ reviewer: false, staff: false })).toEqual([]);
    const staffOnly = reviewWorkspaceFor({ reviewer: false, staff: true })[0]!;
    expect(staffOnly.groups[0]!.items.map((i) => i.to)).toEqual(['/review/status']);
    expect(staffOnly.root).toBe('/review/status');
    const both = reviewWorkspaceFor({ reviewer: true, staff: true })[0]!;
    expect(both.root).toBe('/review');
    expect(both.groups[0]!.items.map((i) => i.to)).toEqual(['/review', '/review/status']);
  });
  it('管理者には、審査の担当でなくても全部出す。開いたときは状況の画面', () => {
    const w = workspacesFor({ isAdmin: true }, [], { reviewer: false, staff: true }).find(
      (x) => x.id === 'review',
    )!;
    expect(w.root).toBe('/review/status');
    expect(w.groups[0]!.items.map((i) => i.to)).toEqual(['/review', '/review/status']);
  });
  it('使える人の並びは 団体 → 審査 → 管理。旧の行がない人も審査は使える', () => {
    const list = workspacesFor({ isAdmin: true }, orgs, { reviewer: true, staff: true });
    expect(list.map((w) => w.id)).toEqual([
      'staff',
      'stage',
      'org:p1',
      'org:p2',
      'review',
      'accounting',
      'admin',
    ]);
    const legacyFalse = workspacesFor({ isAdmin: false, legacy: false }, [], {
      reviewer: true,
      staff: false,
    });
    expect(legacyFalse.map((w) => w.id)).toEqual(['review']);
  });
  it('状況の画面と要件の表は、同じ「状況」の項目で開いている扱い', () => {
    const w = reviewWorkspaceFor({ reviewer: true, staff: true })[0]!;
    expect(currentItem(w, '/review/requirements/r1')?.to).toBe('/review/status');
    expect(currentItem(w, '/review/submissions/s1')?.to).toBe('/review');
  });
});

describe('旧 users の行がない管理者のメニュー（/api/v1 だけの画面）', () => {
  const legacyAdmin = workspacesFor({ isAdmin: true, legacy: false });
  const itemsOf = (id: string) =>
    legacyAdmin.find((w) => w.id === id)?.groups.flatMap((g) => g.items.map((i) => i.to)) ?? [];

  it('管理者には、会計（予算・領収書・立替・担当）も出す', () => {
    expect(itemsOf('accounting')).toEqual([
      '/accounting/receipts',
      '/accounting/budget',
      '/accounting/advances',
      '/accounting/submissions',
    ]);
    // 会計の担当（管理者でない）は、立替と提出まで出る。担当の画面は管理者だけ
    const manager = workspacesFor(
      { isAdmin: false, legacy: false },
      [],
      { reviewer: false, staff: false },
      { canView: true, canManage: true },
    );
    const mgrItems =
      manager.find((w) => w.id === 'accounting')?.groups.flatMap((g) => g.items.map((i) => i.to)) ??
      [];
    expect(mgrItems).toEqual([
      '/accounting/receipts',
      '/accounting/budget',
      '/accounting/advances',
      '/accounting/submissions',
    ]);
    // 見られるだけの人（委員長・部長）は、立替と提出を出さない
    const viewer = workspacesFor(
      { isAdmin: false, legacy: false },
      [],
      { reviewer: false, staff: false },
      { canView: true, canManage: false },
    );
    const viewerItems =
      viewer.find((w) => w.id === 'accounting')?.groups.flatMap((g) => g.items.map((i) => i.to)) ??
      [];
    expect(viewerItems).not.toContain('/accounting/advances');
    expect(viewerItems).not.toContain('/accounting/submissions');
  });
  it('会計を見られる人（部長を含む）には領収書を出す', () => {
    const head = workspacesFor({ isAdmin: false, legacy: true }, [], undefined, { canView: true });
    const tos = (ws: typeof head) =>
      ws.find((w) => w.id === 'accounting')?.groups.flatMap((g) => g.items.map((i) => i.to)) ?? [];
    expect(tos(head)).toContain('/accounting/receipts');
    expect(tos(head)).toContain('/accounting/budget');
  });
  it('管理者には、スタッフのお知らせ・資料と、管理の v1 だけの画面を出す', () => {
    // 審査は、もともと /api/v1 の画面なので、管理者には出す
    expect(legacyAdmin.map((w) => w.id)).toEqual(['staff', 'review', 'accounting', 'admin']);
    expect(itemsOf('staff')).toEqual(['/staff/announcements', '/staff/materials']);
    expect(itemsOf('admin')).toEqual([
      '/admin/participations',
      '/admin/forms',
      '/admin/year',
      '/admin/settings',
    ]);
  });

  it('切り替えた先は、開ける画面（root が絞った中にある）', () => {
    expect(legacyAdmin.find((w) => w.id === 'staff')?.root).toBe('/staff/announcements');
    expect(legacyAdmin.find((w) => w.id === 'admin')?.root).toBe('/admin/participations');
  });

  it('一般の人には出さず、旧 users の行がない人の団体・審査は今のまま', () => {
    expect(workspacesFor({ isAdmin: false, legacy: false })).toEqual([]);
  });
});

describe('お知らせと資料の項目（20-FR-16）', () => {
  const links = ['/staff/announcements', '/staff/materials'];
  const shown = (isAdmin: boolean, review?: { reviewer: boolean; staff: boolean }) =>
    workspacesFor({ isAdmin }, [], review)
      .find((w) => w.id === 'staff')!
      .groups.flatMap((g) => g.items.map((i) => i.to))
      .filter((to) => links.includes(to));

  it('平の実行委員と、担当教員だけの人には出さない', () => {
    expect(shown(false)).toEqual([]);
    expect(shown(false, { reviewer: true, staff: false })).toEqual([]);
  });

  it('役割表に載っている人と管理者には出す', () => {
    expect(shown(false, { reviewer: true, staff: true })).toEqual(links);
    expect(shown(true)).toEqual(links);
  });
});
