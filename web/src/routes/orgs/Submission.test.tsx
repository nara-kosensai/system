// @vitest-environment jsdom
import { TEXTS } from '@/lib/texts';
import { act, cleanup, fireEvent, screen, waitFor, within } from '@testing-library/react';
import { afterEach, describe, expect, it, vi } from 'vitest';
import { ProblemError } from '@/lib/auth';
import { ConflictError } from '@/lib/draftSaver';
import { ConfirmingError } from '@/lib/submissions';
import type { SubmissionConfirmation, SubmissionPageData } from '@/lib/submissions';
import { renderRoute } from '@/test/renderRoute';
import { OrgSubmission } from './Submission';

vi.mock('@/lib/submissions', async (orig) => ({
  ...(await orig<typeof import('@/lib/submissions')>()),
  loadSubmissions: vi.fn(() => Promise.resolve([])),
  submissionApi: {
    get: vi.fn(),
    form: vi.fn(),
    saveDraft: vi.fn(),
    submit: vi.fn(),
    withdraw: vi.fn(),
    revisions: vi.fn(),
    diff: vi.fn(),
    comments: vi.fn(() => Promise.resolve([])),
    addComment: vi.fn(),
    uploadFile: vi.fn(),
    file: vi.fn(),
    confirmation: vi.fn(),
    startConfirmation: vi.fn(),
    cancelConfirmation: vi.fn(),
    confirm: vi.fn(),
  },
}));
import { submissionApi } from '@/lib/submissions';
import { fetchOpenApiMe } from '@/lib/groups';

// 自分の人の id（確認する人の宣誓を見つける）
vi.mock('@/lib/groups', async (orig) => ({
  ...(await orig<typeof import('@/lib/groups')>()),
  fetchOpenApiMe: vi.fn(() => Promise.resolve({ id: 'me1' })),
}));

// jsdom にはない
Element.prototype.scrollIntoView = vi.fn();

const api = vi.mocked(submissionApi);

const schema = {
  type: 'object',
  required: ['name'],
  properties: {
    name: { type: 'string', title: '団体名' },
    note: { type: 'string', title: '補足' },
  },
};

function fixture(over: Partial<SubmissionPageData['form']> = {}): SubmissionPageData {
  return {
    summary: {
      id: 's1',
      requirementId: 'r1',
      name: '団体の概要',
      required: true,
      latePolicy: 'accept_late',
      status: 'draft',
      late: false,
      canEdit: true,
      updatedAt: '2026-01-01T00:00:00Z',
      confirming: false,
    },
    form: {
      submissionId: 's1',
      requirementId: 'r1',
      participationId: 'p1',
      name: '団体の概要',
      formKind: 'form',
      required: true,
      latePolicy: 'accept_late',
      respondentScope: 'participation',
      formVersionId: 'fv1',
      schema,
      uiSchema: {},
      canEdit: true,
      stageCount: 1,
      confirmRoles: [],
      ...over,
    },
    submission: {
      id: 's1',
      participationId: 'p1',
      requirementId: 'r1',
      status: 'draft',
      currentStage: 0,
      late: false,
      version: 3,
      data: { name: '東部高校' },
      fileIds: [],
      updatedAt: '2026-01-01T00:00:00Z',
      formVersionId: 'fv1',
      confirming: false,
    },
  };
}

async function setup(data = fixture()) {
  const r = renderRoute('/orgs/p1/submissions/r1', {
    path: '/orgs/:participationId/submissions/:requirementId',
    element: <OrgSubmission />,
    loaderData: data,
  });
  // 読み込み（loader）のあとに描画されるので、見出しを待つ
  await screen.findByRole('heading', { level: 1, name: '団体の概要' });
  return r;
}

afterEach(() => {
  cleanup();
  vi.clearAllMocks();
});

describe('提出の画面（自動保存・版・提出）', () => {
  it('入力が止まって保存する。版（読んだ版）を付けて送る', async () => {
    api.saveDraft.mockResolvedValue(4);
    await setup();
    fireEvent.change(await screen.findByLabelText('補足'), { target: { value: '新しい補足' } });
    await waitFor(() => expect(api.saveDraft).toHaveBeenCalledTimes(1));
    expect(api.saveDraft).toHaveBeenCalledWith(
      's1',
      3,
      { name: '東部高校', note: '新しい補足' },
      [],
    );
    await waitFor(() => expect(screen.getByText(/保存しました/)).toBeTruthy());
  });

  it('412 は黙って上書きせず、食い違う項目ごとに自分か相手かを選ばせて、そろえた内容を保存する', async () => {
    api.saveDraft.mockRejectedValueOnce(new ConflictError());
    api.get.mockResolvedValueOnce({
      ...fixture().submission,
      version: 5,
      data: { name: '相手が直した名前' },
    });
    await setup();
    fireEvent.change(await screen.findByLabelText(/^団体名/), { target: { value: '自分の名前' } });
    await screen.findByText(TEXTS.submission.conflictTitle);
    expect(api.saveDraft).toHaveBeenCalledTimes(1);
    // 既定は自分の内容。相手の内容を選んで保存すると、相手の版（5）の上に送り直す
    fireEvent.click(
      screen.getByRole('button', {
        name: (name) => name.startsWith(`${TEXTS.conflictPicker.theirs} 相手が直した名前`),
      }),
    );
    fireEvent.click(screen.getByRole('button', { name: TEXTS.conflictPicker.saveSelected }));
    await waitFor(() =>
      expect(api.saveDraft).toHaveBeenLastCalledWith(
        's1',
        5,
        expect.objectContaining({ name: '相手が直した名前' }),
        expect.any(Array),
      ),
    );
    await waitFor(() =>
      expect(screen.getByLabelText<HTMLInputElement>(/^団体名/).value).toBe('相手が直した名前'),
    );
  });

  it('412 で「内容を捨てて相手の内容を読込」を選ぶと、手元の変更は捨てて相手の内容に替える', async () => {
    api.saveDraft.mockRejectedValueOnce(new ConflictError());
    api.get.mockResolvedValueOnce({
      ...fixture().submission,
      version: 5,
      data: { name: '相手が直した名前' },
    });
    await setup();
    fireEvent.change(await screen.findByLabelText(/^団体名/), { target: { value: '自分の名前' } });
    await screen.findByText(TEXTS.submission.conflictTitle);
    fireEvent.click(screen.getByRole('button', { name: TEXTS.submission.takeTheirs }));
    await waitFor(() =>
      expect(screen.getByLabelText<HTMLInputElement>(/^団体名/).value).toBe('相手が直した名前'),
    );
    expect(api.saveDraft).toHaveBeenCalledTimes(1);
  });

  it('編集できない状態（canEdit が偽）は読み取り専用で、入力欄を出さない', async () => {
    await setup(fixture({ canEdit: false }));
    expect(screen.queryByRole('textbox', { name: '団体名' })).toBeNull();
    expect(screen.getByText(TEXTS.submission.noEditPermission)).toBeTruthy();
    expect(screen.queryByRole('button', { name: TEXTS.common.submit })).toBeNull();
  });

  it('422 の項目は、その項目の下に日本語で出し、エラーを表示する', async () => {
    api.submit.mockRejectedValueOnce(
      new ProblemError('提出できません', 422, 'invalid-draft', [
        { pointer: '/name', message: 'x', keyword: 'required' },
      ]),
    );
    await setup();
    fireEvent.click(screen.getAllByRole('button', { name: TEXTS.common.submit })[0]!);
    const dialog = await screen.findByRole('alertdialog');
    fireEvent.click(within(dialog).getByRole('button', { name: TEXTS.common.submit }));
    await screen.findByText(TEXTS.submission.enterValue);
    expect(screen.getByText(TEXTS.submission.invalidFields)).toBeTruthy();
    expect(api.submit).toHaveBeenCalledWith('s1', 3);
  });
});

const sections = {
  'ui:sections': [
    { id: 'a', title: '団体情報', description: '', keys: ['name'] },
    { id: 'b', title: '調理方法', description: '', keys: ['note'] },
  ],
};

const confirmationOf = (over: Partial<SubmissionConfirmation> = {}): SubmissionConfirmation => ({
  confirming: false,
  version: 3,
  confirmers: [{ personId: 'a', name: '田中', roles: ['representative'], pledges: [] }],
  missingRoles: [],
  canConfirm: false,
  complete: false,
  ...over,
});

describe('提出の画面（複数ページ・確認・共有の下書き）', () => {
  it('422 は、最初の項目のあるページへ移り、そこの項目の下に文を出す', async () => {
    api.submit.mockRejectedValueOnce(
      new ProblemError('提出できません', 422, 'invalid-draft', [
        { pointer: '/note', message: 'x', keyword: 'required' },
      ]),
    );
    await setup(fixture({ uiSchema: sections }));
    expect(screen.getByRole('heading', { level: 2, name: '団体情報' })).toBeTruthy();
    fireEvent.click(screen.getAllByRole('button', { name: TEXTS.common.submit })[0]!);
    const dialog = await screen.findByRole('alertdialog');
    fireEvent.click(within(dialog).getByRole('button', { name: TEXTS.common.submit }));
    await screen.findByText(TEXTS.submission.enterValue);
    expect(screen.getByRole('heading', { level: 2, name: '調理方法' })).toBeTruthy();
  });

  it('ページを移っても入力は消えず、戻ると同じ値が出る', async () => {
    await setup(fixture({ uiSchema: sections }));
    fireEvent.click(screen.getByRole('button', { name: TEXTS.common.next }));
    expect(await screen.findByLabelText('補足')).toBeTruthy();
    expect(screen.queryByLabelText(/^団体名/)).toBeNull();
    fireEvent.click(screen.getByRole('button', { name: TEXTS.common.back }));
    expect(screen.getByLabelText<HTMLInputElement>(/^団体名/).value).toBe('東部高校');
  });

  it('確認が要る様式は、提出の代わりに「確認をはじめる」を出す', async () => {
    api.confirmation.mockResolvedValue(confirmationOf());
    await setup(fixture({ confirmRoles: ['representative'] }));
    expect(await screen.findByRole('button', { name: TEXTS.submission.startConfirm })).toBeTruthy();
    expect(screen.queryByRole('button', { name: TEXTS.common.submit })).toBeNull();
  });

  it('確認中は、全員の確認が済むまで提出できず、理由を出す', async () => {
    const d = fixture({ confirmRoles: ['representative'] });
    d.submission.confirming = true;
    api.confirmation.mockResolvedValue(
      confirmationOf({
        confirming: true,
        startedByName: '山田',
        startedAt: '2026-12-20T01:00:00Z',
      }),
    );
    await setup(d);
    const submit = await screen.findByRole('button', { name: TEXTS.common.submit });
    expect((submit as HTMLButtonElement).disabled).toBe(true);
    expect(screen.getByText(TEXTS.submission.needAllConfirmed)).toBeTruthy();
    expect(screen.getByRole('button', { name: TEXTS.submission.stopConfirmEdit })).toBeTruthy();
    expect(screen.queryByRole('textbox', { name: /^団体名/ })).toBeNull();
  });

  it('全員が確認したら、提出できる', async () => {
    const d = fixture({ confirmRoles: ['representative'] });
    d.submission.confirming = true;
    api.confirmation.mockResolvedValue(
      confirmationOf({
        confirming: true,
        complete: true,
        confirmers: [
          {
            personId: 'a',
            name: '田中',
            roles: ['representative'],
            pledges: [],
            confirmedAt: '2026-12-20T02:00:00Z',
          },
        ],
      }),
    );
    await setup(d);
    const submit = await screen.findByRole('button', { name: TEXTS.common.submit });
    await waitFor(() => expect((submit as HTMLButtonElement).disabled).toBe(false));
  });

  it('確認を始める前に、確認する人を見せてから始める', async () => {
    api.confirmation.mockResolvedValue(confirmationOf());
    api.startConfirmation.mockResolvedValueOnce({
      ...fixture().submission,
      confirming: true,
      version: 4,
    });
    await setup(fixture({ confirmRoles: ['representative'] }));
    fireEvent.click(await screen.findByRole('button', { name: TEXTS.submission.startConfirm }));
    const dialog = await screen.findByRole('alertdialog');
    expect(within(dialog).getByText(TEXTS.submission.lockedWhileConfirming)).toBeTruthy();
    expect(within(dialog).getByText(/田中（代表者）/)).toBeTruthy();
    fireEvent.click(within(dialog).getByRole('button', { name: TEXTS.submission.startConfirm }));
    await waitFor(() => expect(api.startConfirmation).toHaveBeenCalledWith('s1', 3));
  });

  it('確認の対象者（編集できない担当教員）は、読み取りの画面と「確認した」だけを出す', async () => {
    const d = fixture({ canEdit: false, confirmRoles: ['supervising_teacher'] });
    d.submission.confirming = true;
    api.confirmation.mockResolvedValue(
      confirmationOf({
        confirming: true,
        canConfirm: true,
        confirmers: [
          { personId: 'me1', name: '佐藤', roles: ['supervising_teacher'], pledges: [] },
        ],
      }),
    );
    api.confirm.mockResolvedValueOnce(
      confirmationOf({ confirming: true, canConfirm: false, complete: true }),
    );
    await setup(d);
    expect(screen.queryByRole('textbox', { name: /^団体名/ })).toBeNull();
    expect(screen.queryByRole('button', { name: TEXTS.common.submit })).toBeNull();
    const button = await screen.findByRole('button', { name: TEXTS.submission.confirmed });
    await waitFor(() => expect(button).not.toBeDisabled());
    fireEvent.click(button);
    await waitFor(() => expect(api.confirm).toHaveBeenCalledWith('s1', 3, []));
  });

  it('ほかの人の変更と衝突しなければ、黙って取り込んで保存し、知らせる', async () => {
    api.saveDraft.mockRejectedValueOnce(new ConflictError()).mockResolvedValueOnce(6);
    api.get.mockResolvedValueOnce({
      ...fixture().submission,
      version: 5,
      data: { name: '相手の名' },
    });
    await setup();
    fireEvent.change(await screen.findByLabelText('補足'), { target: { value: '自分の補足' } });
    await waitFor(() => expect(api.saveDraft).toHaveBeenCalledTimes(2));
    expect(api.saveDraft).toHaveBeenLastCalledWith(
      's1',
      5,
      { name: '相手の名', note: '自分の補足' },
      [],
    );
    expect(screen.getByText(TEXTS.submission.merged)).toBeTruthy();
    expect(screen.queryByRole('alertdialog')).toBeNull();
  });

  it('保存の途中で確認が始まったら、確認中の表示にして、保存できなかった入力を知らせる', async () => {
    api.saveDraft.mockRejectedValueOnce(new ConfirmingError());
    api.get.mockResolvedValueOnce({
      ...fixture().submission,
      version: 5,
      confirming: true,
      data: { name: '東部高校' },
    });
    await setup();
    fireEvent.change(await screen.findByLabelText('補足'), { target: { value: '入力' } });
    await screen.findByText(TEXTS.submission.confirmingStarted);
    expect(screen.getByText(TEXTS.submission.unsavedLost(1))).toBeTruthy();
    expect(api.saveDraft).toHaveBeenCalledTimes(1);
  });

  it('最後に保存した人が分からなければ、最終保存は出さない', async () => {
    await setup(fixture());
    expect(screen.getByText(TEXTS.submission.shareWithOrg)).toBeTruthy();
    expect(screen.queryByText(TEXTS.submission.lastSavedBy, { exact: false })).toBeNull();
  });

  it('団体で共有する下書きは、共有と最終保存の人・時刻を出す', async () => {
    const d = fixture();
    d.submission.draftUpdatedByName = '山田';
    await setup(d);
    expect(screen.getByText(TEXTS.submission.shareWithOrg)).toBeTruthy();
    expect(screen.getByText(`${TEXTS.submission.lastSavedBy} 山田`, { exact: false })).toBeTruthy();
  });

  it('画面が戻ったとき（フォーカス）に、ほかの人が保存した新しい版を入れる（入力がなければ）', async () => {
    api.get.mockResolvedValueOnce({
      ...fixture().submission,
      version: 5,
      data: { name: '相手が直した' },
    });
    await setup();
    window.dispatchEvent(new Event('focus'));
    await waitFor(() =>
      expect(screen.getByLabelText<HTMLInputElement>(/^団体名/).value).toBe('相手が直した'),
    );
  });

  it('フォームが公開後に変わっていたら、新しい様式にして、消えた項目を知らせる', async () => {
    const newSchema = { type: 'object', properties: { name: { type: 'string', title: '団体名' } } };
    api.get.mockResolvedValueOnce({ ...fixture().submission, formVersionId: 'fv2', version: 3 });
    api.form.mockResolvedValueOnce({ ...fixture().form, formVersionId: 'fv2', schema: newSchema });
    await setup();
    window.dispatchEvent(new Event('focus'));
    await screen.findByText(TEXTS.submission.formUpdated);
    expect(screen.queryByLabelText('補足')).toBeNull();
    expect(screen.getByLabelText<HTMLInputElement>(/^団体名/).value).toBe('東部高校');
  });

  it('10 秒ごとに下書きを見て、新しい版があれば入れる（画面が見えているとき）', async () => {
    vi.useFakeTimers({ toFake: ['setInterval', 'clearInterval'] });
    try {
      api.get.mockResolvedValue({
        ...fixture().submission,
        version: 5,
        data: { name: '周期で入った' },
      });
      await setup();
      act(() => {
        vi.advanceTimersByTime(10_000);
      });
      await waitFor(() =>
        expect(screen.getByLabelText<HTMLInputElement>(/^団体名/).value).toBe('周期で入った'),
      );
    } finally {
      vi.useRealTimers();
    }
  });
});

describe('提出の画面（宣誓・確認の記録。11-FR-85）', () => {
  const pledgeConfirmation = (): SubmissionConfirmation => ({
    confirming: true,
    version: 3,
    confirmers: [
      {
        personId: 'me1',
        name: '田中',
        roles: ['representative'],
        pledges: ['担当教員に説明しました。', '指示に従います。'],
      },
    ],
    missingRoles: [],
    canConfirm: true,
    complete: false,
  });
  const confirmingFixture = () => {
    const d = fixture({ confirmRoles: ['representative'] });
    d.submission.confirming = true;
    return d;
  };

  it('宣誓のすべてにチェックするまで「確認した」は押せず、同意した文を送る', async () => {
    api.confirmation.mockResolvedValue(pledgeConfirmation());
    api.confirm.mockResolvedValueOnce({
      ...pledgeConfirmation(),
      canConfirm: false,
      complete: true,
    });
    await setup(confirmingFixture());
    const confirmBtn = await screen.findByRole('button', { name: TEXTS.submission.confirmed });
    expect(confirmBtn).toBeDisabled();
    expect(screen.getByText(TEXTS.submission.checkAllPledges)).toBeTruthy();
    fireEvent.click(screen.getByRole('checkbox', { name: '担当教員に説明しました。' }));
    expect(confirmBtn).toBeDisabled();
    fireEvent.click(screen.getByRole('checkbox', { name: '指示に従います。' }));
    expect(confirmBtn).not.toBeDisabled();
    fireEvent.click(confirmBtn);
    await waitFor(() =>
      expect(api.confirm).toHaveBeenCalledWith('s1', 3, [
        '担当教員に説明しました。',
        '指示に従います。',
      ]),
    );
  });

  it('自分の情報が読めないときは、宣誓を見せられないので「確認した」を押せない', async () => {
    vi.mocked(fetchOpenApiMe).mockRejectedValueOnce(new Error('x'));
    api.confirmation.mockResolvedValue(pledgeConfirmation());
    await setup(confirmingFixture());
    await screen.findByText(TEXTS.submission.loadFailed);
    expect(await screen.findByRole('button', { name: TEXTS.submission.confirmed })).toBeDisabled();
  });

  it('409 pledges-required は、読み直して、チェックを外す', async () => {
    api.confirmation.mockResolvedValue(pledgeConfirmation());
    api.confirm.mockRejectedValueOnce(new ProblemError('宣誓', 409, 'pledges-required'));
    await setup(confirmingFixture());
    for (const name of ['担当教員に説明しました。', '指示に従います。'])
      fireEvent.click(await screen.findByRole('checkbox', { name }));
    fireEvent.click(screen.getByRole('button', { name: TEXTS.submission.confirmed }));
    await screen.findByText(TEXTS.submission.pledgesChanged);
    expect(screen.getByRole('checkbox', { name: '担当教員に説明しました。' })).not.toBeChecked();
    expect(screen.getByRole('checkbox', { name: '指示に従います。' })).not.toBeChecked();
    expect(screen.getByRole('button', { name: TEXTS.submission.confirmed })).toBeDisabled();
  });

  it('提出済みなら、最新の版の確認の記録（名前・時刻・同意した文）を出す', async () => {
    const d = fixture({ confirmRoles: ['representative'] });
    d.submission.status = 'submitted';
    d.submission.submittedAt = '2026-12-20T03:00:00Z';
    api.confirmation.mockResolvedValue(confirmationOf());
    api.revisions.mockResolvedValue([
      {
        number: 1,
        data: {},
        fileIds: [],
        submittedBy: 'u1',
        submittedAt: '2026-12-19T00:00:00Z',
        confirmations: [],
      },
      {
        number: 2,
        data: {},
        fileIds: [],
        submittedBy: 'u1',
        submittedAt: '2026-12-20T03:00:00Z',
        confirmations: [
          {
            personId: 'me1',
            name: '田中',
            roles: ['representative'],
            confirmedAt: '2026-12-20T02:00:00Z',
            pledges: ['担当教員に説明しました。'],
          },
        ],
      },
    ]);
    await setup(d);
    expect(await screen.findByText(TEXTS.common.confirmationRecord)).toBeTruthy();
    expect(screen.getByText('担当教員に説明しました。')).toBeTruthy();
    expect(screen.getByText('田中')).toBeTruthy();
  });

  it('確認の記録が読めなくても、提出の画面は出る', async () => {
    const d = fixture({ confirmRoles: ['representative'] });
    d.submission.status = 'submitted';
    d.submission.submittedAt = '2026-12-20T03:00:00Z';
    api.confirmation.mockResolvedValue(confirmationOf());
    api.revisions.mockRejectedValueOnce(new Error('down'));
    await setup(d);
    expect(screen.queryByText(TEXTS.common.confirmationRecord)).toBeNull();
    expect(screen.getByText(TEXTS.submission.submittedContent)).toBeTruthy();
  });
});
