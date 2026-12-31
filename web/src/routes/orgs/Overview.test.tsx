// @vitest-environment jsdom
import { cleanup, fireEvent, screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { beforeEach, describe, expect, it, vi } from 'vitest';
import { ProblemError } from '@/lib/auth';
import type { ParticipationStatus, SubmissionSummary } from '@/lib/orgs';
import { renderRoute } from '@/test/renderRoute';
import { OrgOverview, type OrgOverviewData } from './Overview';

vi.mock('@/lib/orgs', async (orig) => ({
  ...(await orig<typeof import('@/lib/orgs')>()),
  changeParticipationStatus: vi.fn(),
  fetchParticipation: vi.fn(),
  orgEditApi: { update: vi.fn(), departments: vi.fn() },
  orgExceptionApi: { grant: vi.fn() },
  advisorApi: { set: vi.fn() },
  fetchAdvisorPeople: vi.fn(),
  participationExtraApi: { get: vi.fn(), save: vi.fn() },
}));
vi.mock('@/lib/rosterImport', async (orig) => ({
  ...(await orig<typeof import('@/lib/rosterImport')>()),
  rosterImportApi: { preview: vi.fn(), enqueue: vi.fn(), job: vi.fn() },
}));
vi.mock('@/lib/editionSettings', async (orig) => ({
  ...(await orig<typeof import('@/lib/editionSettings')>()),
  editionSettingsApi: { headcountRules: vi.fn() },
}));
import {
  advisorApi,
  changeParticipationStatus,
  fetchAdvisorPeople,
  fetchParticipation,
  orgEditApi,
  orgExceptionApi,
  participationExtraApi,
  type ParticipationExtra,
} from '@/lib/orgs';
import { editionSettingsApi } from '@/lib/editionSettings';
import { rosterImportApi } from '@/lib/rosterImport';
import { TEXTS } from '@/lib/texts';

const form = (over: Partial<SubmissionSummary>): SubmissionSummary => ({
  confirming: false,
  id: 's1',
  requirementId: 'r1',
  name: '販売届',
  required: true,
  latePolicy: 'reject',
  status: 'draft',
  late: false,
  canEdit: false,
  updatedAt: '2026-01-01T00:00:00Z',
  ...over,
});
const HEAD: OrgOverviewData['head'] = {
  id: 'p1',
  name: '4S',
  kind: 'shop',
  status: 'preparing',
  organizationId: 'o1',
  organizationName: '4S',
  fiscalYearId: 'y1',
  fiscalYearName: null,
  memberships: [],
  advisor: false,
  mine: false,
};
const open = (status: ParticipationStatus, over: Partial<OrgOverviewData> = {}) =>
  renderRoute('/orgs/p1', {
    path: '/orgs/p1',
    element: <OrgOverview />,
    loaderData: {
      head: { ...HEAD, status },
      submissions: [form({}), form({ id: 's2', name: '搬入', status: 'approved' })],
      advisors: null,
      canChangeStatus: true,
      extra: null,
      materials: [],
      ...over,
    } satisfies OrgOverviewData,
  });

describe('出展可の判定（10-FR-31）', () => {
  beforeEach(() => vi.resetAllMocks());

  it('足りないものを示し、確かめてから出展可にする', async () => {
    vi.mocked(changeParticipationStatus).mockRejectedValueOnce(
      new ProblemError('x', 409, 'documents-pending'),
    );
    open('preparing');
    await userEvent.click(await screen.findByRole('button', { name: TEXTS.overview.allowExhibit }));
    const dialog = await screen.findByRole('alertdialog');
    expect(within(dialog).getByText('販売届（下書き）')).toBeTruthy();
    expect(within(dialog).queryByText(/搬入/)).toBeNull();
    expect(changeParticipationStatus).toHaveBeenCalledTimes(1);
    await userEvent.click(
      within(dialog).getByRole('button', { name: TEXTS.overview.allowExhibit }),
    );
    await waitFor(() =>
      expect(changeParticipationStatus).toHaveBeenLastCalledWith('p1', 'ready', true),
    );
  });

  it('足りないものがなければ、確かめずに出展可にする', async () => {
    open('preparing');
    await userEvent.click(await screen.findByRole('button', { name: TEXTS.overview.allowExhibit }));
    await waitFor(() => expect(changeParticipationStatus).toHaveBeenCalledWith('p1', 'ready'));
    expect(screen.queryByRole('alertdialog')).toBeNull();
  });

  it('出展可は準備中に戻せる。管理者でなければ操作を出さない', async () => {
    const { unmount } = open('ready');
    await userEvent.click(
      await screen.findByRole('button', { name: TEXTS.overview.backToPreparing }),
    );
    await waitFor(() => expect(changeParticipationStatus).toHaveBeenCalledWith('p1', 'preparing'));
    unmount();
    open('preparing', { canChangeStatus: false });
    await screen.findByRole('heading', { name: '4S' });
    expect(screen.queryByRole('button', { name: TEXTS.overview.allowExhibit })).toBeNull();
  });
});

describe('団体の情報の編集（管理者）', () => {
  beforeEach(() => vi.resetAllMocks());

  it('開くと今の版と部門を読み、変えた項目だけを読んだ版で送る', async () => {
    vi.mocked(fetchParticipation).mockResolvedValue({
      id: 'p1',
      organizationId: 'o1',
      fiscalYearId: 'y1',
      kind: 'shop',
      name: '4S',
      status: 'preparing',
      location: '中庭',
      extra: {},
      version: 3,
    });
    vi.mocked(orgEditApi.departments).mockResolvedValue([
      { id: 'd1', name: '模擬店部', active: true },
    ]);
    vi.mocked(orgEditApi.update).mockResolvedValue(undefined as never);
    open('preparing');
    await userEvent.click(await screen.findByRole('button', { name: TEXTS.common.edit }));
    const dialog = within(await screen.findByRole('dialog'));
    await waitFor(() => expect(dialog.getByLabelText('場所')).toHaveValue('中庭'));
    await userEvent.clear(dialog.getByLabelText('場所'));
    await userEvent.type(dialog.getByLabelText('場所'), '体育館');
    await userEvent.selectOptions(dialog.getByLabelText('所管部門'), 'd1');
    await userEvent.click(dialog.getByRole('button', { name: TEXTS.common.save }));
    await waitFor(() =>
      expect(orgEditApi.update).toHaveBeenCalledWith('p1', 3, {
        location: '体育館',
        ownerDepartmentId: 'd1',
      }),
    );
  });
});

describe('人数の例外（10-FR-49）', () => {
  beforeEach(() => vi.resetAllMocks());

  it('決まりは人数の規則の名前から選び、理由つきで認める', async () => {
    vi.mocked(editionSettingsApi.headcountRules).mockResolvedValue([
      { role: 'cook', min: 2, max: 0 },
    ] as never);
    vi.mocked(orgExceptionApi.grant).mockResolvedValue(undefined);
    open('preparing');
    await userEvent.click(
      await screen.findByRole('button', { name: TEXTS.overview.allowException }),
    );
    const dialog = within(await screen.findByRole('dialog'));
    await waitFor(() =>
      expect(dialog.getByLabelText(TEXTS.overview.rules)).toHaveValue('headcount-cook-min'),
    );
    await userEvent.type(dialog.getByLabelText(TEXTS.common.reason), '人数が足りるまで');
    await userEvent.click(dialog.getByRole('button', { name: TEXTS.overview.allow }));
    await waitFor(() =>
      expect(orgExceptionApi.grant).toHaveBeenCalledWith(
        'p1',
        'headcount-cook-min',
        '人数が足りるまで',
      ),
    );
  });
});

describe('担当教員（管理者が変える）', () => {
  beforeEach(() => vi.resetAllMocks());
  const advisors = [
    { personId: 't1', displayName: '佐藤', email: 'sato@example.invalid' },
    { personId: 't2', displayName: '山田', email: 'yamada@example.invalid' },
  ];

  it('名前とメールを出す', async () => {
    open('preparing', { advisors });
    expect(await screen.findByText('佐藤')).toBeTruthy();
    expect(screen.getByText('yamada@example.invalid')).toBeTruthy();
  });

  it('外して保存すると、残った担当だけを送る', async () => {
    vi.mocked(fetchAdvisorPeople).mockResolvedValueOnce(advisors);
    vi.mocked(advisorApi.set).mockResolvedValueOnce(undefined);
    open('preparing', { advisors });
    await userEvent.click(
      await screen.findByRole('button', { name: TEXTS.overview.changeAdvisor }),
    );
    const dialog = await screen.findByRole('dialog');
    const row = (await within(dialog).findByText('佐藤')).closest('li') as HTMLElement;
    await userEvent.click(within(row).getByRole('button', { name: TEXTS.common.remove }));
    await userEvent.click(within(dialog).getByRole('button', { name: TEXTS.common.save }));
    await waitFor(() => expect(advisorApi.set).toHaveBeenCalledWith('p1', ['t2']));
  });
});

describe('名簿の取り込み', () => {
  beforeEach(() => vi.resetAllMocks());

  it('管理者でなければ、代表者にも出さない（10-FR-60）', async () => {
    open('preparing', {
      canChangeStatus: false,
      head: { ...HEAD, memberships: [{ id: 'm', role: 'representative' }] },
    });
    await screen.findAllByText('4S');
    expect(screen.queryByLabelText(TEXTS.overview.csvFile)).toBeNull();
  });

  const csvFile = () =>
    new File(['email\nx@example.invalid\n'], 'roster.csv', { type: 'text/csv' });

  it('確認で問題がなければ、待ち行列に入れて結果を出す', async () => {
    vi.mocked(rosterImportApi.preview).mockResolvedValueOnce({
      rows: [
        {
          line: 1,
          email: 'x@example.invalid',
          participation: 'p1',
          role: 'member',
          action: 'add',
          reason: '',
        },
      ],
    });
    vi.mocked(rosterImportApi.enqueue).mockResolvedValueOnce({ jobId: 'j1' });
    vi.mocked(rosterImportApi.job).mockResolvedValueOnce({
      jobId: 'j1',
      status: 'applied',
      error: '',
    });
    open('preparing');
    const input = await screen.findByLabelText<HTMLInputElement>(TEXTS.overview.csvFile);
    await userEvent.upload(input, csvFile());
    await userEvent.click(screen.getByRole('button', { name: TEXTS.overview.confirm }));
    await userEvent.click(
      await screen.findByRole('button', { name: TEXTS.overview.importCount(1) }),
    );
    expect(await screen.findByText(TEXTS.overview.imported)).toBeTruthy();
    expect(rosterImportApi.enqueue).toHaveBeenCalledWith('o1', 'y1', expect.any(String));
  });

  it('衝突があれば取り込めず、行を示す', async () => {
    vi.mocked(rosterImportApi.preview).mockResolvedValueOnce({
      rows: [
        {
          line: 3,
          email: 'y@example.invalid',
          participation: 'p1',
          role: 'member',
          action: 'conflict',
          reason: '別の団体に所属',
        },
      ],
    });
    open('preparing');
    const input = await screen.findByLabelText<HTMLInputElement>(TEXTS.overview.csvFile);
    await userEvent.upload(input, csvFile());
    await userEvent.click(screen.getByRole('button', { name: TEXTS.overview.confirm }));
    expect(await screen.findByText(/3行目 y@example.invalid/)).toBeTruthy();
    expect(screen.queryByRole('button', { name: /件を取り込む/ })).toBeNull();
    expect(rosterImportApi.enqueue).not.toHaveBeenCalled();
  });
});

describe('参加の追加の質問（10-FR-21）', () => {
  // 生成された型は中身が never なので、試験の定義は素の形で作って渡す
  type ExtraFixture = {
    schema: Record<string, unknown>;
    uiSchema: Record<string, unknown>;
    data: Record<string, unknown>;
    version: number;
    canEdit: boolean;
    staffSide: boolean;
  };
  const extra = (over: Partial<ExtraFixture> = {}): ParticipationExtra =>
    ({
      schema: {
        type: 'object',
        properties: {
          note: { type: 'string', title: '備考' },
          memo: { type: 'string', title: '委員会メモ', 'x-editableBy': 'reviewer' },
        },
      },
      uiSchema: { 'ui:order': ['note', 'memo'] },
      data: { note: 'ありがとう', memo: '確認済' },
      version: 3,
      canEdit: true,
      staffSide: false,
      ...over,
    }) as unknown as ParticipationExtra;

  beforeEach(() => {
    vi.clearAllMocks();
    vi.mocked(participationExtraApi.save).mockResolvedValue(extra());
  });

  it('答えを一覧で出し、項目がなければ節を出さない', async () => {
    open('preparing', { extra: extra() });
    expect(await screen.findByText(TEXTS.orgExtra.title)).toBeInTheDocument();
    expect(screen.getByText('ありがとう')).toBeInTheDocument();
    cleanup();
    open('preparing', { extra: extra({ schema: {}, uiSchema: {} }) });
    await screen.findByText('販売届');
    expect(screen.queryByText(TEXTS.orgExtra.title)).toBeNull();
  });

  it('取れなかったときは、概要だけ出す', async () => {
    open('preparing', { extra: null });
    expect(await screen.findByText('販売届')).toBeInTheDocument();
    expect(screen.queryByText(TEXTS.orgExtra.title)).toBeNull();
  });

  it('答えられないときは「回答する」を出さない', async () => {
    open('preparing', { extra: extra({ canEdit: false }) });
    await screen.findByText(TEXTS.orgExtra.title);
    expect(screen.queryByRole('button', { name: TEXTS.orgExtra.answer })).toBeNull();
  });

  it('答えを変えると、読んだ版を If-Match にして、変えた内容を送る', async () => {
    open('preparing', { extra: extra() });
    fireEvent.click(await screen.findByRole('button', { name: TEXTS.orgExtra.answer }));
    const note = await screen.findByLabelText('備考');
    fireEvent.change(note, { target: { value: '来年も' } });
    fireEvent.click(screen.getByRole('button', { name: TEXTS.common.save }));
    await waitFor(() =>
      expect(participationExtraApi.save).toHaveBeenCalledWith('p1', 3, {
        note: '来年も',
      }),
    );
  });

  it('委員会が記入する項目は、委員会の人だけ書け、送る', async () => {
    open('preparing', { extra: extra({ staffSide: true }) });
    fireEvent.click(await screen.findByRole('button', { name: TEXTS.orgExtra.answer }));
    const memo = await screen.findByLabelText(/委員会メモ/);
    expect(memo).not.toBeDisabled();
    fireEvent.change(memo, { target: { value: '完了' } });
    fireEvent.click(screen.getByRole('button', { name: TEXTS.common.save }));
    await waitFor(() =>
      expect(participationExtraApi.save).toHaveBeenCalledWith('p1', 3, {
        note: 'ありがとう',
        memo: '完了',
      }),
    );
  });

  it('委員会が記入する項目は、委員会の人でなければ読むだけ', async () => {
    open('preparing', { extra: extra() });
    fireEvent.click(await screen.findByRole('button', { name: TEXTS.orgExtra.answer }));
    expect((await screen.findAllByText('確認済')).length).toBeGreaterThan(0);
    expect(screen.queryByRole('textbox', { name: /委員会メモ/ })).toBeNull();
  });

  it('422 の項目は、その項目の下に出す', async () => {
    vi.mocked(participationExtraApi.save).mockRejectedValue(
      new ProblemError('invalid', 422, 'invalid-extra', [
        { pointer: '/note', message: 'required', keyword: 'required' },
      ]),
    );
    open('preparing', { extra: extra() });
    fireEvent.click(await screen.findByRole('button', { name: TEXTS.orgExtra.answer }));
    fireEvent.click(await screen.findByRole('button', { name: TEXTS.common.save }));
    expect(await screen.findByText(TEXTS.submission.enterValue)).toBeInTheDocument();
  });
});
