// @vitest-environment jsdom
import { TEXTS } from '@/lib/texts';
import { fireEvent, screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { beforeEach, describe, expect, it, vi } from 'vitest';
import { ProblemError } from '@/lib/auth';
import type {
  AdminFiscalYear,
  FormVersionDetail,
  Requirement,
  ReviewerRole,
  ReviewStage,
  TargetField,
} from '@/lib/documentsAdmin';
import { DRAFT_VERSION, draftKey, type FormDraft } from '@/lib/formEditorDraft';
import { renderRoute } from '@/test/renderRoute';
import { AdminForm, type AdminFormData } from './AdminForm';

vi.mock('@/lib/documentsAdmin', async (orig) => {
  const actual = await orig<typeof import('@/lib/documentsAdmin')>();
  return {
    ...actual,
    formApi: { ...actual.formApi, create: vi.fn(), saveDraft: vi.fn(), version: vi.fn() },
    requirementApi: {
      ...actual.requirementApi,
      create: vi.fn(),
      update: vi.fn(),
      publish: vi.fn(),
      replaceStages: vi.fn(),
      revise: vi.fn(),
    },
  };
});
import { formApi, requirementApi } from '@/lib/documentsAdmin';

const edition: AdminFiscalYear = {
  id: 'y2',
  number: 2026,
  name: '2026年度',
  status: 'prep',
  isCurrent: true,
  days: ['2026-12-05'],
};

const requirement = (over: Partial<Requirement> = {}): Requirement => ({
  id: 'r1',
  fiscalYearId: 'y2',
  name: '販売届',
  formVersionId: 'v1',
  targetKinds: ['shop'],
  required: true,
  status: 'draft',
  ...over,
});

const version = (over: Partial<FormVersionDetail> = {}): FormVersionDetail => ({
  id: 'v1',
  templateId: 't1',
  number: 2025,
  published: false,
  schema: { type: 'object', properties: { note: { type: 'string', title: '備考' } } },
  uiSchema: { 'ui:order': ['note'] },
  ...over,
});

/** 審査の担当（年度をまたいで共通。模擬店の担当は作られたもの） */
const roles: ReviewerRole[] = [
  { key: 'officer', name: '主事・主事補', builtin: true, assignable: true, inUse: true },
  { key: 'shop-staff', name: '模擬店担当者', builtin: false, assignable: true, inUse: false },
];

const stages: ReviewStage[] = [
  { role: 'shop-staff', passRule: 'one', deadlineBusinessDays: 3 },
  { role: 'officer', passRule: 'all', deadlineBusinessDays: 5 },
];

const newData = (over: Partial<AdminFormData> = {}): AdminFormData => ({
  personId: 'p1',
  edition,
  forms: [],
  roles,
  requirement: null,
  version: null,
  stages: [],
  targetFields: [],
  ...over,
});
const editData = (over: Partial<AdminFormData> = {}): AdminFormData =>
  newData({ requirement: requirement(), version: version(), stages, ...over });

const render = (data: AdminFormData) =>
  renderRoute(
    data.requirement ? '/admin/forms/r1?edition=y2' : '/admin/forms/new?edition=y2',
    {
      path: data.requirement ? '/admin/forms/r1' : '/admin/forms/new',
      element: <AdminForm />,
      loaderData: data,
    },
    [{ path: '/admin/forms/:requirementId', element: <p>詳細へ移りました</p> }],
  );
const button = (name: string) => screen.findByRole('button', { name });
const stepNav = () => screen.getByRole('navigation', { name: TEXTS.adminForm.progress });
/** ステップを直接選ぶ（段の移動は確かめない） */
const goStep = async (label: RegExp) => {
  await screen.findByRole('navigation', { name: TEXTS.adminForm.progress });
  await userEvent.click(within(stepNav()).getByRole('button', { name: label }));
};
const NEW_KEY = draftKey('p1', 'y2', null);

beforeEach(() => {
  vi.resetAllMocks();
  localStorage.clear();
  vi.mocked(formApi.create).mockResolvedValue({ id: 't9', versionId: 'v9' });
  vi.mocked(requirementApi.create).mockResolvedValue({ id: 'r9' });
});

/** 新しいフォームの名前と対象を入れて、②へ進む */
async function fillBasics(name: string) {
  await userEvent.type(await screen.findByLabelText(TEXTS.common.name), name);
  await userEvent.click(await button(TEXTS.common.next));
  await userEvent.click(await button(TEXTS.common.next));
}

describe('フォームの作成（SPEC-11 11-FR-05・10）', () => {
  it('3 つの段で、項目・対象・公開までを行う', async () => {
    const { router } = render(newData());
    await userEvent.type(await screen.findByLabelText(TEXTS.common.name), '当日の準備');
    await userEvent.click(screen.getByRole('checkbox', { name: '展示' }));
    await userEvent.click(screen.getByRole('checkbox', { name: '企画' }));
    await userEvent.click(await button(TEXTS.common.next));
    expect(document.activeElement).toBe(
      await screen.findByRole('heading', { name: TEXTS.adminForm.stepSchedule }),
    );
    await userEvent.click(await button(TEXTS.common.next));
    await goStep(/^項目/);
    await userEvent.click(await button('短い文'));
    await userEvent.type(screen.getByLabelText('項目名'), '搬入の時刻');
    await userEvent.click(screen.getByRole('checkbox', { name: TEXTS.common.required }));
    await userEvent.click(await button(TEXTS.common.publish));
    const dialog = await screen.findByRole('alertdialog');
    expect(within(dialog).getByText(TEXTS.adminForm.targetsLine('模擬店'))).toBeTruthy();
    expect(within(dialog).getByText(TEXTS.adminForm.unitLine('団体ごとに1つ'))).toBeTruthy();
    expect(within(dialog).getByText(TEXTS.adminForm.reviewLine(TEXTS.common.none))).toBeTruthy();
    await userEvent.click(within(dialog).getByRole('button', { name: TEXTS.common.publish }));

    await waitFor(() => expect(requirementApi.publish).toHaveBeenCalledWith('r9'));
    const [id, schema, ui] = vi.mocked(formApi.saveDraft).mock.calls[0]!;
    expect(id).toBe('v9');
    expect(schema).toMatchObject({
      required: ['q1'],
      properties: { q1: { type: 'string', title: '搬入の時刻' } },
    });
    expect(ui).toEqual({ 'ui:order': ['q1'] });
    expect(requirementApi.create).toHaveBeenCalledWith(
      'y2',
      expect.objectContaining({
        name: '当日の準備',
        formVersionId: 'v9',
        targetKinds: ['shop'],
        respondentScope: 'participation',
        confirmRoles: [],
      }),
    );
    await waitFor(() => expect(router.state.location.pathname).toBe('/admin/forms/r9'));
  });

  it('次へは今の段だけ確かめ、直すところを出して進まない', async () => {
    render(newData());
    await userEvent.click(await button(TEXTS.common.next));
    expect(await screen.findByText(TEXTS.adminForm.enterName)).toBeTruthy();
    expect(screen.getByRole('heading', { name: TEXTS.adminForm.stepBasics })).toBeTruthy();
    expect(screen.queryByText(TEXTS.adminForm.enterItemName)).toBeNull();
    expect(within(stepNav()).getByRole('button', { name: /^基本情報/ }).textContent).toContain(
      '入力に不足',
    );
  });

  it('進み具合は、今の段と段の数を読み上げられる形で出す', async () => {
    render(newData());
    const bar = await screen.findByRole('progressbar', { name: TEXTS.adminForm.progress });
    expect(bar).toHaveAttribute('aria-valuetext', '1 / 3 基本情報');
    await fillBasics('届');
    expect(screen.getByRole('progressbar', { name: TEXTS.adminForm.progress })).toHaveAttribute(
      'aria-valuetext',
      '3 / 3 項目',
    );
  });

  it('名前・対象・項目名が足りなければ、保存せずにその段へ移す', async () => {
    render(newData());
    for (const l of ['模擬店', '展示', '企画'])
      await userEvent.click(await screen.findByRole('checkbox', { name: l }));
    await goStep(/^項目/);
    await userEvent.click(await button('1つ選ぶ'));
    await userEvent.click(await button(TEXTS.adminForm.saveDraft));
    expect(document.activeElement).toBe(
      await screen.findByRole('heading', { name: TEXTS.adminForm.stepBasics }),
    );
    expect(screen.getByText(TEXTS.adminForm.enterName)).toBeTruthy();
    expect(screen.getByText(TEXTS.adminForm.needTarget)).toBeTruthy();
    expect(formApi.create).not.toHaveBeenCalled();
    await goStep(/^項目/);
    expect(screen.getByText(TEXTS.adminForm.enterItemName)).toBeTruthy();
    expect(screen.getByText(TEXTS.adminForm.selectOneOption)).toBeTruthy();
  });

  it('途中で失敗しても、もう一度保存すると定義を作り直さずに続ける', async () => {
    vi.mocked(requirementApi.create).mockRejectedValueOnce(new Error('通信に失敗しました'));
    render(newData());
    await userEvent.type(await screen.findByLabelText(TEXTS.common.name), '届');
    await userEvent.click(await button(TEXTS.adminForm.saveDraft));
    expect(await screen.findByText('通信に失敗しました')).toBeTruthy();
    await userEvent.click(await button(TEXTS.adminForm.saveDraft));
    await waitFor(() => expect(requirementApi.replaceStages).toHaveBeenCalledWith('r9', []));
    expect(formApi.create).toHaveBeenCalledTimes(1);
  });

  it('項目がなければ公開できない', async () => {
    render(newData());
    await fillBasics('届');
    await goStep(/^項目/);
    await userEvent.click(await button(TEXTS.common.publish));
    expect(await screen.findByText(TEXTS.adminForm.needItems)).toBeTruthy();
    expect(screen.queryByRole('alertdialog')).toBeNull();
  });

  it('確認する役割を選ぶと、保存の本文に入り、プレビューのボタンが変わる', async () => {
    render(newData());
    await fillBasics('届');
    await goStep(/^受付/);
    await userEvent.click(await screen.findByRole('checkbox', { name: '担当教員' }));
    await userEvent.click(await button(TEXTS.adminForm.saveDraft));
    await waitFor(() =>
      expect(requirementApi.create).toHaveBeenCalledWith(
        'y2',
        expect.objectContaining({ confirmRoles: ['supervising_teacher'] }),
      ),
    );
  });

  it('プレビューは編集と別のタブで、入力は保存されないと示す', async () => {
    render(newData());
    await fillBasics('届');
    await goStep(/^項目/);
    await userEvent.click(await button('短い文'));
    await userEvent.click(screen.getByRole('tab', { name: TEXTS.adminForm.previewStep }));
    expect(await screen.findByRole('region', { name: TEXTS.adminForm.preview })).toBeTruthy();
    expect(screen.getByText(TEXTS.formPreview.notSaved)).toBeTruthy();
    expect(screen.queryByLabelText('項目名')).toBeNull();
    expect(screen.getByRole('button', { name: TEXTS.common.submit })).toBeDisabled();
  });

  it('プレビューの最後のボタンは、確認する役割があれば「確認をはじめる」', async () => {
    render(newData());
    await fillBasics('届');
    await goStep(/^受付/);
    await userEvent.click(await screen.findByRole('checkbox', { name: '代表者' }));
    await goStep(/^項目/);
    await userEvent.click(screen.getByRole('tab', { name: TEXTS.adminForm.previewStep }));
    expect(
      await screen.findByRole('button', { name: TEXTS.submission.startConfirm }),
    ).toBeDisabled();
  });

  it('セクションを足すと、今の項目はセクション1に入り、セクション2が増える', async () => {
    render(editData());
    await goStep(/^項目/);
    await userEvent.click(await button(TEXTS.adminForm.addSection));
    expect(await screen.findByDisplayValue('セクション1')).toBeTruthy();
    expect(screen.getByDisplayValue('セクション2')).toBeTruthy();
    await userEvent.click(await button(TEXTS.adminForm.saveDraft));
    await waitFor(() => expect(formApi.saveDraft).toHaveBeenCalled());
    const ui: Record<string, unknown> = vi.mocked(formApi.saveDraft).mock.calls[0]![2]!;
    expect(ui['ui:sections']).toEqual([
      { id: expect.any(String) as string, title: 'セクション1', description: '', keys: ['note'] },
      { id: expect.any(String) as string, title: 'セクション2', description: '', keys: [] },
    ]);
  });

  it('項目のないセクションは公開できず、その段へ移す', async () => {
    render(
      editData({
        version: version({
          uiSchema: {
            'ui:order': ['note'],
            'ui:sections': [
              { id: 's1', title: '団体', description: '', keys: ['note'] },
              { id: 's2', title: '調理', description: '', keys: [] },
            ],
          },
        }),
      }),
    );
    await goStep(/^項目/);
    await userEvent.click(await button(TEXTS.common.publish));
    expect(await screen.findByText(TEXTS.adminForm.emptySection)).toBeTruthy();
    expect(screen.queryByRole('alertdialog')).toBeNull();
  });
});

describe('フォームの作成の控え（ブラウザ）', () => {
  const stored = (over: Partial<FormDraft> = {}): FormDraft => ({
    v: DRAFT_VERSION,
    savedAt: '2026-12-20T01:02:03.000Z',
    snapshot: null,
    form: {
      name: '途中の名前',
      formVersionId: '',
      targetKinds: ['shop', 'exhibit', 'stage'],
      targetConditions: [],
      required: true,
      opensAt: '',
      dueAt: '',
      submitterRoles: ['representative'],
      confirmRoles: [],
      confirmPledges: [],
      latePolicy: 'reject',
      resubmitFromReturnedStage: false,
      respondentScope: 'participation',
      respondentRoles: [],
    },
    stages: [],
    base: { schema: {}, uiSchema: {} },
    items: [],
    sections: [],
    type: 'form',
    source: '__blank__',
    step: 'schedule',
    ...over,
  });

  it('続きから、を選ぶと、控えの内容と段で続けられる', async () => {
    localStorage.setItem(NEW_KEY, JSON.stringify(stored()));
    render(newData());
    expect(await screen.findByText(TEXTS.adminForm.editingWarning)).toBeTruthy();
    await userEvent.click(await button(TEXTS.adminForm.resume));
    expect(await screen.findByRole('heading', { name: TEXTS.adminForm.stepSchedule })).toBeTruthy();
    await goStep(/^基本情報/);
    expect(screen.getByLabelText<HTMLInputElement>(TEXTS.common.name).value).toBe('途中の名前');
  });

  it('新しく作成を選ぶと、控えを消して空から始める', async () => {
    localStorage.setItem(NEW_KEY, JSON.stringify(stored()));
    render(newData());
    await userEvent.click(await button(TEXTS.adminForm.createNew));
    await waitFor(() => expect(screen.queryByText(TEXTS.adminForm.editingWarning)).toBeNull());
    expect(localStorage.getItem(NEW_KEY)).toBeNull();
    expect(screen.getByLabelText<HTMLInputElement>(TEXTS.common.name).value).toBe('');
  });

  it('保存するとブラウザの控えは消える', async () => {
    render(newData());
    await userEvent.type(await screen.findByLabelText(TEXTS.common.name), '届');
    await waitFor(() => expect(localStorage.getItem(NEW_KEY)).not.toBeNull());
    await userEvent.click(await button(TEXTS.adminForm.saveDraft));
    await waitFor(() => expect(requirementApi.create).toHaveBeenCalled());
    expect(localStorage.getItem(NEW_KEY)).toBeNull();
  });
});

describe('フォームの編集', () => {
  it('項目・設定・審査の段をまとめて保存する', async () => {
    render(editData());
    await goStep(/^項目/);
    const title = await screen.findByLabelText('項目名');
    fireEvent.change(title, { target: { value: '連絡事項' } });
    await goStep(/^受付/);
    fireEvent.change(
      screen.getByLabelText(TEXTS.adminForm.deadlineBusinessDays, { selector: '#st-days-0' }),
      {
        target: { value: '2' },
      },
    );
    await userEvent.click(await button(TEXTS.adminForm.saveDraft));
    await waitFor(() =>
      expect(requirementApi.replaceStages).toHaveBeenCalledWith('r1', [
        { role: 'shop-staff', passRule: 'one', deadlineBusinessDays: 2 },
        { role: 'officer', passRule: 'all', deadlineBusinessDays: 5 },
      ]),
    );
    expect(formApi.create).not.toHaveBeenCalled();
    expect(formApi.saveDraft).toHaveBeenCalledWith(
      'v1',
      expect.objectContaining({ properties: { note: { type: 'string', title: '連絡事項' } } }),
      expect.anything(),
    );
    expect(requirementApi.update).toHaveBeenCalledWith(
      'r1',
      expect.objectContaining({ formVersionId: 'v1', targetKinds: ['shop'] }),
    );
  });

  it('再提出の始め方の説明は、押すと開き、チェックは動かさない', async () => {
    render(editData());
    await goStep(/^受付/);
    const check = screen.getByRole('checkbox', {
      name: (name) => name.includes(TEXTS.adminForm.resubmitFromStage),
    });
    const before = check.getAttribute('aria-checked');
    const help = screen.getByRole('button', { name: TEXTS.adminForm.resubmitHelp });
    await userEvent.click(help);
    const tip = await screen.findByRole('tooltip');
    expect(tip).toHaveTextContent(TEXTS.adminForm.resubmitOff);
    expect(help).toHaveAttribute('aria-describedby', tip.id);
    expect(check).toHaveAttribute('aria-checked', before);
    await userEvent.keyboard('{Escape}');
    await waitFor(() => expect(screen.queryByRole('tooltip')).toBeNull());
  });

  it('公開した版を使っている下書きは、新しい定義に移してから直す', async () => {
    render(editData({ version: version({ published: true }) }));
    await goStep(/^項目/);
    fireEvent.change(await screen.findByLabelText('項目名'), { target: { value: '連絡事項' } });
    await userEvent.click(await button(TEXTS.adminForm.saveDraft));
    await waitFor(() =>
      expect(requirementApi.update).toHaveBeenCalledWith(
        'r1',
        expect.objectContaining({ formVersionId: 'v9' }),
      ),
    );
    expect(formApi.saveDraft).toHaveBeenCalledWith('v9', expect.anything(), expect.anything());
  });

  it('担当教員の段は1営業日にでき、0にすると直す文を出して保存しない', async () => {
    render(
      editData({
        stages: [{ role: 'supervising_teacher', passRule: 'all', deadlineBusinessDays: 3 }],
      }),
    );
    await goStep(/^受付/);
    fireEvent.change(await screen.findByLabelText(TEXTS.adminForm.deadlineBusinessDays), {
      target: { value: '1' },
    });
    expect(screen.queryByText(TEXTS.adminForm.minDeadline)).toBeNull();
    fireEvent.change(screen.getByLabelText(TEXTS.adminForm.deadlineBusinessDays), {
      target: { value: '0' },
    });
    expect(await screen.findByText(TEXTS.adminForm.minDeadline)).toBeTruthy();
    await userEvent.click(await button(TEXTS.adminForm.saveDraft));
    expect(requirementApi.update).not.toHaveBeenCalled();
  });

  it('JSON を直すと項目に反映し、形が不正な間は保存しない', async () => {
    render(editData());
    await goStep(/^項目/);
    const json = await screen.findByLabelText(TEXTS.adminForm.itemDefinition);
    fireEvent.change(json, { target: { value: '{' } });
    expect(await screen.findByText(TEXTS.adminForm.invalidJson)).toBeTruthy();
    await userEvent.click(await button(TEXTS.adminForm.saveDraft));
    expect(requirementApi.update).not.toHaveBeenCalled();
    fireEvent.change(json, {
      target: { value: '{"properties":{"a":{"type":"boolean","title":"参加する"}}}' },
    });
    expect(await screen.findByDisplayValue('参加する')).toBeTruthy();
    expect(screen.queryByText(TEXTS.adminForm.invalidJson)).toBeNull();
  });

  it('JSON のセクションは、画面に出て往復する', async () => {
    render(
      editData({
        version: version({
          schema: {
            type: 'object',
            properties: {
              note: { type: 'string', title: '備考' },
              tel: { type: 'string', title: '電話' },
            },
          },
          uiSchema: {
            'ui:order': ['note', 'tel'],
            'ui:sections': [
              { id: 's1', title: '団体', description: '', keys: ['note'] },
              { id: 's2', title: '連絡', description: '', keys: ['tel'] },
            ],
          },
        }),
      }),
    );
    await goStep(/^項目/);
    expect(await screen.findByDisplayValue('団体')).toBeTruthy();
    expect(screen.getByDisplayValue('連絡')).toBeTruthy();
  });

  it('公開したフォームは「更新」で変え、影響を確かめてから書く（通知しない）', async () => {
    vi.mocked(requirementApi.revise)
      .mockResolvedValueOnce({
        formVersionId: 'v2',
        added: [{ key: 'q_1a2b3c4d', title: '新しい' }],
        removed: [{ key: 'note', title: '備考', answers: 12, drafts: 3 }],
        changedDrafts: 3,
      })
      .mockResolvedValueOnce({
        formVersionId: 'v2',
        added: [{ key: 'q_1a2b3c4d', title: '新しい' }],
        removed: [{ key: 'note', title: '備考', answers: 12, drafts: 3 }],
        changedDrafts: 3,
      });
    render(
      editData({
        requirement: requirement({ status: 'published' }),
        version: version({ published: true }),
      }),
    );
    await goStep(/^項目/);
    await userEvent.click(await button('短い文'));
    fireEvent.change(screen.getAllByLabelText('項目名').at(-1)!, { target: { value: '新しい' } });
    await userEvent.click(await button(TEXTS.common.update));
    const dialog = await screen.findByRole('alertdialog');
    expect(within(dialog).getByText(TEXTS.adminForm.addedCount(1))).toBeTruthy();
    expect(within(dialog).getByText(TEXTS.adminForm.answerCounts('備考', 12, 3))).toBeTruthy();
    expect(within(dialog).getByText(TEXTS.adminForm.removedItems)).toBeTruthy();
    expect(requirementApi.revise).toHaveBeenNthCalledWith(
      1,
      'r1',
      expect.objectContaining({ baseFormVersionId: 'v1', dryRun: true, notify: false }),
    );
    await userEvent.click(within(dialog).getByRole('button', { name: TEXTS.common.update }));
    await waitFor(() =>
      expect(requirementApi.revise).toHaveBeenNthCalledWith(
        2,
        'r1',
        expect.objectContaining({ dryRun: false, notify: false }),
      ),
    );
    const body = vi.mocked(requirementApi.revise).mock.calls[1]![1];
    expect(body.message).toBeUndefined();
    expect(Object.keys(body.schema.properties as object)).toEqual([
      'note',
      expect.stringMatching(/^q_[0-9a-f]{8}$/),
    ]);
  });

  it('通知するを選ぶと、本文を添えて書く', async () => {
    vi.mocked(requirementApi.revise).mockResolvedValue({
      formVersionId: 'v2',
      added: [],
      removed: [],
      changedDrafts: 0,
    });
    render(
      editData({
        requirement: requirement({ status: 'published' }),
        version: version({ published: true }),
      }),
    );
    await userEvent.click(await screen.findByRole('checkbox', { name: /^必須/ }));
    await userEvent.click(await button(TEXTS.common.update));
    const dialog = await screen.findByRole('alertdialog');
    await userEvent.click(within(dialog).getByRole('radio', { name: /通知する/ }));
    await userEvent.type(within(dialog).getByLabelText(/連絡/), '締切を延ばしました');
    await userEvent.click(within(dialog).getByRole('button', { name: TEXTS.common.update }));
    await waitFor(() =>
      expect(requirementApi.revise).toHaveBeenLastCalledWith(
        'r1',
        expect.objectContaining({ dryRun: false, notify: true, message: '締切を延ばしました' }),
      ),
    );
  });

  it('更新で、ほかの人の更新と分かったら、再読込を促す', async () => {
    vi.mocked(requirementApi.revise).mockRejectedValue(
      new ProblemError('changed', 409, 'requirement-changed'),
    );
    render(
      editData({
        requirement: requirement({ status: 'published' }),
        version: version({ published: true }),
      }),
    );
    await userEvent.click(await screen.findByRole('checkbox', { name: /^必須/ }));
    await userEvent.click(await button(TEXTS.common.update));
    expect(await screen.findByText(TEXTS.adminForm.changedByOther)).toBeTruthy();
    expect(screen.queryByRole('alertdialog')).toBeNull();
  });

  it('公開したフォームは、回答の単位と団体の既存の選択を変えられず、審査も変えられない', async () => {
    render(
      editData({
        requirement: requirement({ status: 'published' }),
        version: version({ published: true }),
      }),
    );
    expect(await screen.findByText(TEXTS.adminForm.publishedNotice)).toBeTruthy();
    expect(screen.getByLabelText(TEXTS.adminForm.respondentUnit, { exact: false })).toHaveAttribute(
      'data-disabled',
    );
    expect(screen.getByRole('checkbox', { name: /模擬店/ })).toHaveAttribute('data-disabled');
    expect(screen.getByRole('checkbox', { name: /展示/ })).not.toBeDisabled();
    expect(screen.queryByRole('button', { name: TEXTS.common.publish })).toBeNull();
    expect(screen.queryByRole('button', { name: TEXTS.adminForm.saveDraft })).toBeNull();
    expect(screen.getByRole('link', { name: TEXTS.adminForm.aggregate })).toHaveAttribute(
      'href',
      '/admin/forms/r1/results',
    );
    await goStep(/^受付/);
    expect(
      screen.getByRole('checkbox', {
        name: (name) => name.includes(TEXTS.adminForm.resubmitFromStage),
      }),
    ).toHaveAttribute('data-disabled');
    await goStep(/^項目/);
    expect(screen.getByLabelText('種類')).toHaveAttribute('data-disabled');
  });
});

describe('提出前の確認の宣誓（11-FR-85）', () => {
  /** 代表者の確認を選んで、②の宣誓の欄を開く */
  async function pickRepresentative() {
    render(newData());
    await fillBasics('届');
    await goStep(/^受付/);
    await userEvent.click(await screen.findByRole('checkbox', { name: '代表者' }));
  }

  it('確認する役割を選ぶと、その役割の宣誓の欄を出し、空の文は送らない', async () => {
    await pickRepresentative();
    expect(screen.queryByText(TEXTS.adminForm.mustCheckAll)).toBeNull();
    await userEvent.click(await button(TEXTS.adminForm.addPledge));
    await userEvent.click(await button(TEXTS.adminForm.addPledge));
    await userEvent.type(
      screen.getByLabelText(TEXTS.adminForm.pledge('代表者', 1)),
      '  説明をしました。 ',
    );
    await userEvent.type(screen.getByLabelText(TEXTS.adminForm.pledge('代表者', 2)), '   ');
    expect(screen.getByText(TEXTS.adminForm.mustCheckAll)).toBeTruthy();
    await userEvent.click(await button(TEXTS.adminForm.saveDraft));
    await waitFor(() =>
      expect(requirementApi.create).toHaveBeenCalledWith(
        'y2',
        expect.objectContaining({
          confirmRoles: ['representative'],
          confirmPledges: [{ role: 'representative', statements: ['説明をしました。'] }],
        }),
      ),
    );
  });

  it('宣誓は10個まで。10個になると追加を止める', async () => {
    await pickRepresentative();
    for (let i = 0; i < 10; i++) await userEvent.click(await button(TEXTS.adminForm.addPledge));
    expect(screen.getByLabelText(TEXTS.adminForm.pledge('代表者', 10))).toBeTruthy();
    expect(await button(TEXTS.adminForm.addPledge)).toBeDisabled();
    expect(screen.getByText(TEXTS.adminForm.pledgeLimit(10))).toBeTruthy();
  });

  it('宣誓を削除すると、その文は消える', async () => {
    await pickRepresentative();
    await userEvent.click(await button(TEXTS.adminForm.addPledge));
    await userEvent.type(screen.getByLabelText(TEXTS.adminForm.pledge('代表者', 1)), '最初の文');
    await userEvent.click(await button(TEXTS.adminForm.addPledge));
    await userEvent.click(
      screen.getByRole('button', { name: TEXTS.adminForm.removePledge('代表者', 1) }),
    );
    expect(screen.queryByLabelText(TEXTS.adminForm.pledge('代表者', 2))).toBeNull();
    expect(
      screen.getByLabelText<HTMLTextAreaElement>(TEXTS.adminForm.pledge('代表者', 1)).value,
    ).toBe('');
  });

  it('役割の選択を外すと、その役割の宣誓も消え、選び直すと空から始まる', async () => {
    await pickRepresentative();
    await userEvent.click(await button(TEXTS.adminForm.addPledge));
    await userEvent.type(screen.getByLabelText(TEXTS.adminForm.pledge('代表者', 1)), '消える文');
    const role = screen.getByRole('checkbox', { name: '代表者' });
    await userEvent.click(role);
    expect(screen.queryByText(TEXTS.adminForm.pledgesOf('代表者'))).toBeNull();
    await userEvent.click(role);
    expect(screen.queryByLabelText(TEXTS.adminForm.pledge('代表者', 1))).toBeNull();
    expect(await button(TEXTS.adminForm.addPledge)).toBeTruthy();
  });

  it('同じ役割の中で同じ文があれば、その段で止めて保存しない', async () => {
    await pickRepresentative();
    await userEvent.click(await button(TEXTS.adminForm.addPledge));
    await userEvent.click(await button(TEXTS.adminForm.addPledge));
    await userEvent.type(screen.getByLabelText(TEXTS.adminForm.pledge('代表者', 1)), '同じ文');
    await userEvent.type(screen.getByLabelText(TEXTS.adminForm.pledge('代表者', 2)), ' 同じ文 ');
    await userEvent.click(await button(TEXTS.adminForm.saveDraft));
    expect(await screen.findByText(TEXTS.adminForm.duplicatePledge)).toBeTruthy();
    expect(requirementApi.create).not.toHaveBeenCalled();
  });

  it('1000字を超える文は、その欄の下に短い文を出し、保存しない', async () => {
    await pickRepresentative();
    await userEvent.click(await button(TEXTS.adminForm.addPledge));
    fireEvent.change(screen.getByLabelText(TEXTS.adminForm.pledge('代表者', 1)), {
      target: { value: 'あ'.repeat(1001) },
    });
    expect(await screen.findByText(TEXTS.adminForm.tooLong(1000))).toBeTruthy();
    await userEvent.click(await button(TEXTS.adminForm.saveDraft));
    expect(requirementApi.create).not.toHaveBeenCalled();
  });

  it('公開の確認の一覧は、役割の名前に宣誓の数を付ける', async () => {
    render(editData());
    await goStep(/^受付/);
    await userEvent.click(await screen.findByRole('checkbox', { name: '代表者' }));
    await userEvent.click(await button(TEXTS.adminForm.addPledge));
    await userEvent.click(await button(TEXTS.adminForm.addPledge));
    await userEvent.type(screen.getByLabelText(TEXTS.adminForm.pledge('代表者', 1)), '一つ目');
    await userEvent.type(screen.getByLabelText(TEXTS.adminForm.pledge('代表者', 2)), '二つ目');
    await goStep(/^項目/);
    await userEvent.click(await button(TEXTS.common.publish));
    const dialog = await screen.findByRole('alertdialog');
    expect(
      within(dialog).getByText(
        TEXTS.adminForm.confirmLine(TEXTS.adminForm.roleWithPledges('代表者', 2)),
      ),
    ).toBeTruthy();
  });
});

describe('対象の条件（11-FR-10）', () => {
  const shopFields: TargetField[] = [
    {
      kind: 'shop',
      key: 'food',
      title: '食品',
      options: [
        { value: 'yes', label: '食品あり' },
        { value: 'no', label: '食品なし' },
      ],
    },
  ];

  it('種類が1つのときだけ条件を出し、保存の本文に入れる', async () => {
    render(newData({ targetFields: shopFields }));
    await userEvent.type(await screen.findByLabelText(TEXTS.common.name), '届');
    await userEvent.click(await screen.findByRole('checkbox', { name: '展示' }));
    await userEvent.click(screen.getByRole('checkbox', { name: '企画' }));
    await userEvent.click(await screen.findByRole('checkbox', { name: '食品あり' }));
    await userEvent.click(await button(TEXTS.adminForm.saveDraft));
    await waitFor(() =>
      expect(requirementApi.create).toHaveBeenCalledWith(
        'y2',
        expect.objectContaining({
          targetKinds: ['shop'],
          targetConditions: [{ key: 'food', values: ['yes'] }],
        }),
      ),
    );
  });

  it('種類を増やすと、条件は空になり、条件の欄も消える', async () => {
    render(newData({ targetFields: shopFields }));
    await userEvent.type(await screen.findByLabelText(TEXTS.common.name), '届');
    await userEvent.click(screen.getByRole('checkbox', { name: '展示' }));
    await userEvent.click(screen.getByRole('checkbox', { name: '企画' }));
    await userEvent.click(await screen.findByRole('checkbox', { name: '食品あり' }));
    await userEvent.click(screen.getByRole('checkbox', { name: '展示' }));
    expect(screen.queryByRole('checkbox', { name: '食品あり' })).toBeNull();
    await userEvent.click(await button(TEXTS.adminForm.saveDraft));
    await waitFor(() =>
      expect(requirementApi.create).toHaveBeenCalledWith(
        'y2',
        expect.objectContaining({ targetConditions: [] }),
      ),
    );
  });

  it('公開したあとは条件を変えられず、外すことだけできる', async () => {
    render(
      editData({
        requirement: requirement({
          status: 'published',
          targetConditions: [{ key: 'food', values: ['yes'] }],
        }),
        targetFields: shopFields,
      }),
    );
    const yes = await screen.findByRole('checkbox', { name: '食品あり' });
    expect(yes).toHaveAttribute('data-disabled');
    expect(yes).toBeChecked();
    await userEvent.click(await button(TEXTS.adminForm.clearConditions));
    expect(screen.getByRole('checkbox', { name: '食品あり' })).not.toBeChecked();
  });

  it('定義から消えた項目の条件は、下書きでも外せる（見えないまま残らない）', async () => {
    render(
      editData({
        requirement: requirement({
          status: 'draft',
          targetConditions: [{ key: 'removed', values: ['yes'] }],
        }),
        targetFields: [],
      }),
    );
    await userEvent.click(await button(TEXTS.adminForm.clearConditions));
    expect(screen.queryByRole('button', { name: TEXTS.adminForm.clearConditions })).toBeNull();
  });

  it('条件のない古い控え（宣誓と同じ扱い）は、捨てずに続きから読める', async () => {
    const form: Record<string, unknown> = {
      name: '古い控え',
      formVersionId: '',
      targetKinds: ['shop', 'exhibit', 'stage'],
      required: true,
      opensAt: '',
      dueAt: '',
      submitterRoles: ['representative'],
      confirmRoles: [],
      latePolicy: 'reject',
      resubmitFromReturnedStage: false,
      respondentScope: 'participation',
      respondentRoles: [],
    };
    const old = {
      v: DRAFT_VERSION,
      savedAt: '2026-12-20T01:02:03.000Z',
      snapshot: null,
      form,
      stages: [],
      base: { schema: {}, uiSchema: {} },
      items: [],
      sections: [],
      type: 'form',
      source: '__blank__',
      step: 'basic',
    };
    localStorage.setItem(NEW_KEY, JSON.stringify(old));
    render(newData({ targetFields: shopFields }));
    await userEvent.click(await button(TEXTS.adminForm.resume));
    expect(await screen.findByDisplayValue('古い控え')).toBeTruthy();
  });
});
