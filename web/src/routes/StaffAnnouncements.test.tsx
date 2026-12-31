// @vitest-environment jsdom
import { fireEvent, screen, waitFor, within } from '@testing-library/react';
import { beforeEach, describe, expect, it, vi } from 'vitest';
import type { FiscalYearRef } from '@/lib/reviews';
import type { AnnouncementSummary, AnnouncementTargetOptions } from '@/lib/announcements';
import { isoToJstInput } from '@/lib/datetime';
import { ProblemError } from '@/lib/auth';
import { renderRoute } from '@/test/renderRoute';
import { StaffAnnouncements, type StaffAnnouncementsData } from './StaffAnnouncements';

vi.mock('@/lib/auth', async (orig) => ({
  ...(await orig<typeof import('@/lib/auth')>()),
  v1: vi.fn(),
}));
import { v1 } from '@/lib/auth';
import { TEXTS } from '@/lib/texts';

const T = TEXTS.staffAnnouncements;

const year: FiscalYearRef = {
  id: 'y2',
  number: 2,
  name: '2026年度',
  status: 'session',
  isCurrent: true,
};

const options: AnnouncementTargetOptions = {
  participations: [
    { id: 'p1', name: '焼きそば', organizationName: '1年A組', kind: 'shop' },
    { id: 'p2', name: 'お化け屋敷', organizationName: '2年B組', kind: 'stage' },
  ],
  fields: [
    {
      kind: 'shop',
      key: 'food',
      title: '食品',
      options: [
        { value: 'yes', label: '食品あり' },
        { value: 'no', label: '食品なし' },
      ],
    },
    { kind: 'exhibit', key: 'outdoor', title: '屋外', options: [{ value: 'true', label: '屋外' }] },
  ],
};

const sent: AnnouncementSummary = {
  id: 'a1',
  title: '集合時刻の変更',
  body: '',
  link: '',
  status: 'sent',
  recipientCount: 12,
  readCount: 5,
  createdAt: '2026-12-19T01:00:00Z',
  sentAt: '2026-12-20T01:00:00Z',
  sentBy: 'u1',
  canManage: false,
};

const data = (over: Partial<StaffAnnouncementsData> = {}): StaffAnnouncementsData => ({
  isAdmin: false,
  years: [year],
  year,
  history: [sent],
  options,
  ...over,
});

const open = (d: StaffAnnouncementsData) =>
  renderRoute('/staff/announcements', {
    path: '/staff/announcements',
    element: <StaffAnnouncements />,
    loaderData: d,
  });

/** 送る・件数を確かめる・既読などの通信を、路径で返し分ける */
const api = (count = 3, recipients: { items: unknown[] } = { items: [] }) =>
  vi.mocked(v1).mockImplementation((path: string) => {
    if (path.endsWith('/recipients')) return Promise.resolve(recipients);
    if (path.endsWith('/cancel')) return Promise.resolve(undefined);
    return Promise.resolve({ recipientCount: count });
  });

const sendBodies = () =>
  vi
    .mocked(v1)
    .mock.calls.filter(([p]) => p === '/announcements')
    .map(([, , body]) => body as Record<string, unknown>);

const countBtn = () => screen.getByRole('button', { name: T.checkCount });
const sendBtn = () => screen.getByRole('button', { name: T.send });
/** 確認のダイアログの中の確定・キャンセル */
const confirmIn = async () => within(await screen.findByRole('alertdialog'));

describe('お知らせの配信（SPEC-12 12-FR-30〜33）', () => {
  beforeEach(() => {
    vi.clearAllMocks();
    api();
  });

  it('全体は管理者にだけ出す', async () => {
    open(data());
    expect(await screen.findByRole('button', { name: '展示' })).toBeInTheDocument();
    expect(screen.queryByRole('button', { name: '全員（スタッフ）' })).toBeNull();
  });

  it('管理者には全体も出す', async () => {
    open(data({ isAdmin: true }));
    expect(await screen.findByRole('button', { name: '全員（スタッフ）' })).toBeInTheDocument();
  });

  it('送った記録に、状態・宛先の数・既読の数を出す', async () => {
    open(data());
    expect(await screen.findByText('集合時刻の変更')).toBeInTheDocument();
    expect(screen.getByText(T.statusLabel.sent)).toBeInTheDocument();
    expect(screen.getByText(/12人/)).toBeInTheDocument();
    expect(screen.getByText(new RegExp(T.readCount(5)))).toBeInTheDocument();
  });

  it('確かめていなくても送れ、数えてから確認を出し、確定で送る', async () => {
    open(data());
    fireEvent.click(await screen.findByRole('button', { name: '模擬店' }));
    fireEvent.change(screen.getByLabelText(TEXTS.common.title), { target: { value: '集合' } });
    expect(sendBtn()).toBeEnabled();

    fireEvent.click(sendBtn());
    const dialog = await confirmIn();
    expect(dialog.getByText(T.confirmSendTitle(3))).toBeInTheDocument();
    const body = {
      fiscalYearId: 'y2',
      title: '集合',
      targets: [{ kind: 'participation_kind', participationKind: 'shop' }],
    };
    expect(v1).toHaveBeenCalledWith('/announcements', 'POST', { ...body, dryRun: true });

    fireEvent.click(dialog.getByRole('button', { name: T.sendTo(3) }));
    await waitFor(() => expect(sendBodies()).toContainEqual({ ...body, dryRun: false }));
    expect(sendBodies().filter((b) => b.dryRun === false)).toHaveLength(1);
  });

  it('確認でキャンセルしたら送らない', async () => {
    open(data());
    fireEvent.click(await screen.findByRole('button', { name: '展示' }));
    fireEvent.change(screen.getByLabelText(TEXTS.common.title), { target: { value: '集合' } });
    fireEvent.click(sendBtn());
    const dialog = await confirmIn();
    fireEvent.click(dialog.getByRole('button', { name: TEXTS.confirmDialog.cancel }));
    await waitFor(() => expect(screen.queryByRole('alertdialog')).toBeNull());
    expect(sendBodies().some((b) => b.dryRun === false)).toBe(false);
  });

  it('人数を確かめたあとも、送るときは確認を出す', async () => {
    open(data());
    fireEvent.click(await screen.findByRole('button', { name: '展示' }));
    fireEvent.change(screen.getByLabelText(TEXTS.common.title), { target: { value: '集合' } });
    fireEvent.click(countBtn());
    fireEvent.click(await screen.findByRole('button', { name: T.sendTo(3) }));
    const dialog = await confirmIn();
    expect(sendBodies().some((b) => b.dryRun === false)).toBe(false);
    fireEvent.click(dialog.getByRole('button', { name: T.sendTo(3) }));
    await waitFor(() =>
      expect(v1).toHaveBeenCalledWith('/announcements', 'POST', {
        fiscalYearId: 'y2',
        title: '集合',
        targets: [{ kind: 'participation_kind', participationKind: 'exhibit' }],
        dryRun: false,
      }),
    );
  });

  it('相手を選んでいないとき、理由を出して通信しない', async () => {
    open(data());
    fireEvent.change(await screen.findByLabelText(TEXTS.common.title), {
      target: { value: '集合' },
    });
    fireEvent.click(sendBtn());
    // 欄の下の文と、押したときの理由
    await waitFor(() => expect(screen.getAllByText(T.problem.chooseAudience)).toHaveLength(2));
    expect(sendBodies()).toHaveLength(0);
  });

  it('0人のときは送らず、届く人がいないと出す', async () => {
    api(0);
    open(data());
    fireEvent.click(await screen.findByRole('button', { name: '展示' }));
    fireEvent.change(screen.getByLabelText(TEXTS.common.title), { target: { value: '集合' } });
    fireEvent.click(sendBtn());
    expect(await screen.findByText(T.noRecipients)).toBeInTheDocument();
    expect(screen.queryByRole('alertdialog')).toBeNull();
    expect(sendBodies().some((b) => b.dryRun === false)).toBe(false);
  });

  it('管理者は全員（スタッフ）に送れる', async () => {
    open(data({ isAdmin: true }));
    fireEvent.click(await screen.findByRole('button', { name: '全員（スタッフ）' }));
    fireEvent.change(screen.getByLabelText(TEXTS.common.title), { target: { value: '集合' } });
    fireEvent.click(sendBtn());
    const dialog = await confirmIn();
    fireEvent.click(dialog.getByRole('button', { name: T.sendTo(3) }));
    await waitFor(() =>
      expect(sendBodies()).toContainEqual({
        fiscalYearId: 'y2',
        title: '集合',
        targets: [{ kind: 'all_staff' }],
        dryRun: false,
      }),
    );
  });

  it('送るのを続けて押しても、数えるのは一度だけ', async () => {
    open(data());
    fireEvent.click(await screen.findByRole('button', { name: '展示' }));
    fireEvent.change(screen.getByLabelText(TEXTS.common.title), { target: { value: '集合' } });
    fireEvent.click(sendBtn());
    fireEvent.click(sendBtn());
    await confirmIn();
    expect(sendBodies().filter((b) => b.dryRun === true)).toHaveLength(1);
  });

  it('送信に失敗したら、その理由を出す', async () => {
    vi.mocked(v1).mockImplementation((_path: string, _method?: string, body?: unknown) =>
      (body as { dryRun?: boolean } | undefined)?.dryRun === false
        ? Promise.reject(new Error('送れませんでした'))
        : Promise.resolve({ recipientCount: 3 }),
    );
    open(data());
    fireEvent.click(await screen.findByRole('button', { name: '展示' }));
    fireEvent.change(screen.getByLabelText(TEXTS.common.title), { target: { value: '集合' } });
    fireEvent.click(sendBtn());
    const dialog = await confirmIn();
    fireEvent.click(dialog.getByRole('button', { name: T.sendTo(3) }));
    expect(await screen.findByText('送れませんでした')).toBeInTheDocument();
  });

  it('送るときは dryRun を false にする', async () => {
    open(data());
    fireEvent.click(await screen.findByRole('button', { name: '展示' }));
    fireEvent.change(screen.getByLabelText(TEXTS.common.title), { target: { value: '集合' } });
    fireEvent.click(countBtn());
    fireEvent.click(await screen.findByRole('button', { name: T.sendTo(3) }));
    const dialog = await confirmIn();
    fireEvent.click(dialog.getByRole('button', { name: T.sendTo(3) }));
    await waitFor(() =>
      expect(v1).toHaveBeenCalledWith('/announcements', 'POST', {
        fiscalYearId: 'y2',
        title: '集合',
        targets: [{ kind: 'participation_kind', participationKind: 'exhibit' }],
        dryRun: false,
      }),
    );
  });

  it('条件を選ぶと、条件つきの対象で件数を確かめ直す必要がある', async () => {
    open(data());
    fireEvent.click(await screen.findByRole('button', { name: '模擬店' }));
    fireEvent.click(await screen.findByRole('checkbox', { name: '食品あり' }));
    fireEvent.change(screen.getByLabelText(TEXTS.common.title), { target: { value: '集合' } });
    fireEvent.click(countBtn());
    await waitFor(() =>
      expect(sendBodies()).toContainEqual({
        fiscalYearId: 'y2',
        title: '集合',
        targets: [
          {
            kind: 'participation_kind',
            participationKind: 'shop',
            conditions: [{ key: 'food', values: ['yes'] }],
          },
        ],
        dryRun: true,
      }),
    );
    expect(await screen.findByRole('button', { name: T.sendTo(3) })).toBeEnabled();

    // 条件を変えたら、数えた件数は消える（送るときに、新しい条件でまた数える）
    fireEvent.click(screen.getByRole('checkbox', { name: '食品なし' }));
    expect(screen.getByRole('button', { name: T.send })).toBeEnabled();
    expect(screen.queryByText(T.reach(3))).toBeNull();
  });

  it('団体を選んで、代表者だけに送る', async () => {
    open(data());
    fireEvent.click(await screen.findByRole('button', { name: TEXTS.announcements.announceChoicesPicked }));
    fireEvent.change(screen.getByLabelText(T.searchOrg), { target: { value: 'お化け' } });
    fireEvent.click(screen.getByRole('checkbox', { name: /お化け屋敷/ }));
    expect(screen.queryByRole('checkbox', { name: /焼きそば/ })).toBeNull();
    fireEvent.change(screen.getByLabelText(T.searchOrg), { target: { value: '' } });
    fireEvent.click(screen.getByRole('checkbox', { name: /焼きそば/ }));
    fireEvent.change(screen.getByLabelText(TEXTS.common.title), { target: { value: '集合' } });
    fireEvent.click(countBtn());
    await waitFor(() =>
      expect(sendBodies()).toContainEqual({
        fiscalYearId: 'y2',
        title: '集合',
        targets: [{ kind: 'participation_representatives', participationIds: ['p2', 'p1'] }],
        dryRun: true,
      }),
    );
  });

  it('予約は、日本時間の日時を ISO にして送り、予約の文を出す', async () => {
    open(data());
    fireEvent.click(await screen.findByRole('button', { name: '展示' }));
    fireEvent.change(screen.getByLabelText(TEXTS.common.title), { target: { value: '集合' } });
    fireEvent.click(screen.getByRole('button', { name: T.scheduleAt }));

    const at = new Date(Date.now() + 2 * 24 * 60 * 60_000);
    at.setSeconds(0, 0);
    fireEvent.change(screen.getByLabelText(T.scheduledAt), {
      target: { value: isoToJstInput(at.toISOString()) },
    });
    fireEvent.click(countBtn());
    await waitFor(() =>
      expect(sendBodies()).toContainEqual(
        expect.objectContaining({ dryRun: true, scheduledAt: at.toISOString() }),
      ),
    );
    fireEvent.click(await screen.findByRole('button', { name: T.scheduleTo(3) }));
    const dialog = await confirmIn();
    fireEvent.click(dialog.getByRole('button', { name: T.scheduleTo(3) }));
    await waitFor(() =>
      expect(sendBodies()).toContainEqual(
        expect.objectContaining({ dryRun: false, scheduledAt: at.toISOString() }),
      ),
    );
  });

  it('予約は過去の日時を送れない', async () => {
    open(data());
    fireEvent.click(await screen.findByRole('button', { name: '展示' }));
    fireEvent.change(screen.getByLabelText(TEXTS.common.title), { target: { value: '集合' } });
    fireEvent.click(screen.getByRole('button', { name: T.scheduleAt }));
    const past = new Date(Date.now() - 60 * 60_000);
    fireEvent.change(screen.getByLabelText(T.scheduledAt), {
      target: { value: isoToJstInput(past.toISOString()) },
    });
    expect(screen.getByText(T.problem.past)).toBeInTheDocument();
    expect(countBtn()).toBeDisabled();
  });

  it('予約は取り消せる（確認のあと）', async () => {
    api(3);
    open(
      data({
        history: [
          {
            ...sent,
            id: 's1',
            title: '明日の集合',
            status: 'scheduled',
            sentAt: undefined,
            scheduledAt: '2026-12-28T01:00:00Z',
            canManage: true,
          },
        ],
      }),
    );
    fireEvent.click(await screen.findByRole('button', { name: T.cancelSchedule }));
    const dialog = await screen.findByRole('alertdialog');
    fireEvent.click(within(dialog).getByRole('button', { name: T.cancelSchedule }));
    await waitFor(() => expect(v1).toHaveBeenCalledWith('/announcements/s1/cancel', 'POST'));
  });

  it('送った配信の既読の状況は、未読と既読を分けて名前を出す', async () => {
    api(3, {
      items: [
        { displayName: '山田', participations: ['焼きそば'], read: false },
        { displayName: '佐藤', participations: ['お化け屋敷'], read: true },
      ],
    });
    open(data({ history: [{ ...sent, canManage: true }] }));
    fireEvent.click(await screen.findByRole('button', { name: T.readStatus }));
    const dialog = await screen.findByRole('dialog');
    expect(await within(dialog).findByText('山田')).toBeInTheDocument();
    expect(within(dialog).getByText('佐藤')).toBeInTheDocument();
    expect(within(dialog).getByText('焼きそば')).toBeInTheDocument();
    expect(v1).toHaveBeenCalledWith('/announcements/a1/recipients');
  });

  it('既読の数がない配信は、既読の数を出さない', async () => {
    const noRead: AnnouncementSummary = { ...sent, readCount: undefined };
    open(data({ history: [noRead] }));
    await screen.findByText('集合時刻の変更');
    expect(screen.queryByText(/既読 \d+人/)).toBeNull();
  });

  it('既読の状況は、送った人と管理者にだけ出す', async () => {
    open(data({ history: [{ ...sent, canManage: false }] }));
    await screen.findByText('集合時刻の変更');
    expect(screen.queryByRole('button', { name: T.readStatus })).toBeNull();
  });
});

describe('お知らせの添付と本文（12-FR-35・36）', () => {
  const clean = (id: string, name: string) => ({
    id,
    name,
    kind: 'pdf' as const,
    size: 10,
    sha256: '',
    status: 'clean' as const,
    encrypted: false,
    previewStatus: 'none' as const,
  });
  /** 送る・件数・添付の通信を、路径で返し分ける（files は与えた応答） */
  const apiWithFiles = (files: (path: string) => Promise<unknown>) =>
    vi.mocked(v1).mockImplementation((path: string) => {
      if (path === '/files:presign') return Promise.resolve({ mode: 'direct' });
      if (path === '/files') return files(path);
      if (path.endsWith('/recipients')) return Promise.resolve({ items: [] });
      return Promise.resolve({ recipientCount: 3 });
    });
  const pick = (...files: File[]) =>
    fireEvent.change(screen.getByLabelText(T.attachments), { target: { files } });
  const pdf = (name = '案内.pdf') => new File(['%PDF-1.4'], name, { type: 'application/pdf' });

  // 全体の試験と並べて流すと、読み込みが遅くなるので、待ちは長めにする
  const slow = { timeout: 15_000 };
  const fillAndCount = async () => {
    fireEvent.click(await screen.findByRole('button', { name: '模擬店' }, slow));
    fireEvent.change(screen.getByLabelText(TEXTS.common.title), { target: { value: '集合' } });
    fireEvent.click(countBtn());
    await screen.findByRole('button', { name: T.sendTo(3) }, slow);
  };

  beforeEach(() => {
    vi.clearAllMocks();
  });

  it('添付を上げると、送るときに fileIds で送る', async () => {
    apiWithFiles(() => Promise.resolve(clean('f1', '案内.pdf')));
    open(data());
    await screen.findByRole('button', { name: '模擬店' });
    pick(pdf());
    // 「見る」は送り終わった添付にだけ出る（送っている間も名前は出るので、名前では待てない）
    expect(await screen.findByText(TEXTS.filePreview.view, {}, slow)).toBeInTheDocument();
    expect(screen.getByText('案内.pdf')).toBeInTheDocument();
    await fillAndCount();

    fireEvent.click(screen.getByRole('button', { name: T.sendTo(3) }));
    fireEvent.click((await confirmIn()).getByRole('button', { name: T.sendTo(3) }));
    await waitFor(() => expect(sendBodies()).toHaveLength(2));
    expect(sendBodies().at(-1)).toMatchObject({ dryRun: false, fileIds: ['f1'] });
  }, 15_000);

  it('添付は、送り終わった順でなく、選んだ順に並べて送る', async () => {
    const done: ((v: unknown) => void)[] = [];
    apiWithFiles(() => new Promise((r) => done.push(r)));
    open(data());
    await fillAndCount();
    pick(pdf('一.pdf'), pdf('二.pdf'));
    await waitFor(() => expect(done).toHaveLength(2), slow);
    // 通信の順は決まらないので、名前で返す先を確かめる
    const names = vi
      .mocked(v1)
      .mock.calls.filter(([p]) => p === '/files')
      .map((args) => (JSON.stringify(args).includes('一.pdf') ? '一.pdf' : '二.pdf'));
    const finish = (name: '一.pdf' | '二.pdf', id: string) =>
      done[names.indexOf(name)]?.(clean(id, name));
    finish('二.pdf', 'f2');
    expect(await screen.findAllByText(TEXTS.filePreview.view, {}, slow)).toHaveLength(1);
    finish('一.pdf', 'f1');
    await waitFor(() => expect(screen.getAllByText(TEXTS.filePreview.view)).toHaveLength(2), slow);
    fireEvent.click(countBtn());
    fireEvent.click(await screen.findByRole('button', { name: T.sendTo(3) }, slow));
    fireEvent.click((await confirmIn()).getByRole('button', { name: T.sendTo(3) }));
    await waitFor(() => expect(sendBodies().at(-1)).toMatchObject({ dryRun: false }));
    expect(sendBodies().at(-1)).toMatchObject({ fileIds: ['f1', 'f2'] });
  }, 15_000);

  it('上げている間は、送っていると理由を出して送らない', async () => {
    apiWithFiles((path) => (path === '/files' ? new Promise(() => undefined) : Promise.resolve()));
    open(data());
    await fillAndCount();
    pick(pdf());
    expect(await screen.findByText(T.attachSending)).toBeInTheDocument();
    fireEvent.click(screen.getByRole('button', { name: T.sendTo(3) }));
    expect(await screen.findByText(T.stopAttachBusy)).toBeInTheDocument();
    expect(screen.queryByRole('alertdialog')).toBeNull();
    expect(sendBodies()).toHaveLength(1);
  });

  it('送れなかった添付が残っているとき、理由を出して送らない', async () => {
    apiWithFiles(() => Promise.reject(new ProblemError('', 415, 'unsupported-type')));
    open(data());
    await screen.findByRole('button', { name: '模擬店' });
    pick(pdf());
    expect(await screen.findByText(T.attachFailed.type)).toBeInTheDocument();
    fireEvent.click(screen.getByRole('button', { name: '模擬店' }));
    fireEvent.change(screen.getByLabelText(TEXTS.common.title), { target: { value: '集合' } });
    fireEvent.click(sendBtn());
    expect(await screen.findByText(T.stopAttachFailed)).toBeInTheDocument();
    expect(screen.queryByRole('alertdialog')).toBeNull();
    expect(sendBodies()).toHaveLength(0);
  });

  it('送れなかった添付は、理由をファイルごとに出し、外せる', async () => {
    apiWithFiles(() => Promise.reject(new ProblemError('', 415, 'unsupported-type')));
    open(data());
    await screen.findByRole('button', { name: '模擬店' });
    pick(pdf('案内.pdf'));
    expect(await screen.findByText(T.attachFailed.type)).toBeInTheDocument();
    fireEvent.click(screen.getByRole('button', { name: TEXTS.filePreview.remove }));
    expect(screen.queryByText('案内.pdf')).toBeNull();
  });

  it('種類が違うファイルは送らずに、その理由を出す', async () => {
    apiWithFiles(() => Promise.resolve(clean('f1', 'x')));
    open(data());
    await screen.findByRole('button', { name: '模擬店' });
    pick(new File(['x'], '実行.exe'));
    expect(await screen.findByText(T.attachFailed.type)).toBeInTheDocument();
    expect(vi.mocked(v1).mock.calls.some(([p]) => p === '/files')).toBe(false);
  });

  it('受け取る人の見え方を、送る前に確かめられる。貼り付けた KOS の URL は「開く」になる', async () => {
    localStorage.setItem('markdown-editor-mode', 'markdown');
    apiWithFiles(() => Promise.resolve(clean('f1', 'x')));
    open(data());
    const body = await screen.findByRole('textbox', { name: T.body });
    fireEvent.change(body, { target: { value: '**太字**です' } });
    expect(screen.getByText(T.bodyCount(8))).toBeInTheDocument();
    const link = screen.getByLabelText(T.link);
    fireEvent.change(link, { target: { value: `${window.location.origin}/shifts` } });
    fireEvent.blur(link);
    expect(link).toHaveValue('/shifts');
    fireEvent.click(screen.getByRole('button', { name: T.recipientPreview }));
    const dialog = within(await screen.findByRole('dialog', { name: T.untitled }));
    expect((await dialog.findByText('太字')).tagName).toBe('STRONG');
    expect(dialog.getByRole('link', { name: TEXTS.notice.open })).toHaveAttribute(
      'href',
      '/shifts',
    );
    localStorage.clear();
  });

  it('送った記録から全文を開ける', async () => {
    apiWithFiles(() => Promise.resolve(clean('f1', 'x')));
    open(
      data({ history: [{ ...sent, body: '**8時**集合', attachments: [clean('f9', '地図.pdf')] }] }),
    );
    expect(await screen.findByText(/添付 1件/)).toBeInTheDocument();
    fireEvent.click(screen.getByRole('button', { name: T.viewContent }));
    const dialog = await screen.findByRole('dialog');
    expect(within(dialog).getByText('地図.pdf')).toBeInTheDocument();
  });
});
