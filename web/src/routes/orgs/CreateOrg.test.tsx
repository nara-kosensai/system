// @vitest-environment jsdom
import { cleanup, fireEvent, screen, waitFor } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { afterEach, describe, expect, it, vi } from 'vitest';
import { ProblemError } from '@/lib/auth';
import { gradeApi } from '@/lib/grade';
import { myParticipationApi, type MyParticipation } from '@/lib/orgs';
import { TEXTS } from '@/lib/texts';
import { renderRoute } from '@/test/renderRoute';
import { OrgCreate } from './CreateOrg';

const mine = (kind: MyParticipation['kind']): MyParticipation => ({
  id: `p-${kind}`,
  name: '既存',
  kind,
  status: 'applied',
  organizationId: 'o',
  organizationName: '団体',
  fiscalYearId: 'y',
  fiscalYearName: '今年度',
  isCurrent: true,
  memberships: [{ id: `m-${kind}`, role: 'member' }],
  advisor: false,
});

const setup = (participations: MyParticipation[], grade: number | null = null) =>
  renderRoute('/orgs/new', {
    path: '/orgs/new',
    element: <OrgCreate />,
    loaderData: { participations, grade: { canRegister: true, grade } },
  });

const fill = async (orgName: string, name: string) => {
  fireEvent.change(await screen.findByLabelText(TEXTS.orgCreate.orgName), {
    target: { value: orgName },
  });
  fireEvent.change(screen.getByLabelText(TEXTS.orgCreate.name), { target: { value: name } });
};

afterEach(() => {
  cleanup();
  vi.restoreAllMocks();
});

describe('団体を作る（10-FR-79）', () => {
  it('今年度の全区分に入っていれば、フォームの代わりに作れない理由を出す', async () => {
    setup([mine('exhibit'), mine('shop'), mine('stage')]);
    expect(await screen.findByText(TEXTS.orgCreate.allTaken)).toBeInTheDocument();
    expect(screen.queryByRole('button', { name: TEXTS.orgCreate.create })).toBeNull();
  });

  it('入っている区分は選べず、作ると代表者として構成員の画面へ移る', async () => {
    const create = vi.spyOn(myParticipationApi, 'create').mockResolvedValue({ id: 'new-p' });
    setup([mine('shop')]);
    await fill('団体A', '展示A');
    // 模擬店は今年度に入っているので、区分に出ない
    await screen.findByLabelText(TEXTS.orgCreate.kind);
    const submit = screen.getByRole('button', { name: TEXTS.orgCreate.create });
    expect(submit).toBeEnabled();
    fireEvent.click(submit);
    await waitFor(() => expect(create).toHaveBeenCalledTimes(1));
    expect(create).toHaveBeenCalledWith({
      kind: 'exhibit',
      organizationKind: 'club',
      organizationName: '団体A',
      name: '展示A',
    });
  });

  it('締切を過ぎたら、その理由を出す', async () => {
    vi.spyOn(myParticipationApi, 'create').mockRejectedValue(
      new ProblemError('x', 409, 'deadline-passed'),
    );
    setup([]);
    await fill('団体A', '展示A');
    fireEvent.click(await screen.findByRole('button', { name: TEXTS.orgCreate.create }));
    expect(await screen.findByText(TEXTS.orgCreate.deadline)).toBeInTheDocument();
  });

  it('模擬店は学年が3年生以上でないと作れず、選んだ学年は作る前に登録する', async () => {
    const set = vi.spyOn(gradeApi, 'set').mockResolvedValue(undefined);
    const create = vi.spyOn(myParticipationApi, 'create').mockResolvedValue({ id: 'new-p' });
    // 模擬店だけを選べる
    setup([mine('exhibit'), mine('stage')]);
    await fill('団体A', 'A店');
    const submit = screen.getByRole('button', { name: TEXTS.orgCreate.create });
    const pick = async (g: number) => {
      await userEvent.click(screen.getByLabelText(TEXTS.orgCreate.grade));
      await userEvent.click(await screen.findByRole('option', { name: TEXTS.grade.option(g) }));
    };
    expect(submit).toBeDisabled();
    await pick(2);
    expect(submit).toBeDisabled();
    expect(screen.getByRole('alert')).toHaveTextContent(TEXTS.orgCreate.gradeNote);
    await pick(3);
    expect(submit).toBeEnabled();
    fireEvent.click(submit);
    await waitFor(() => expect(create).toHaveBeenCalledTimes(1));
    expect(set).toHaveBeenCalledWith(3);
  });
});
