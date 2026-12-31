// @vitest-environment jsdom
import { screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { beforeEach, describe, expect, it, vi } from 'vitest';
import type { Material } from '@/lib/materials';
import { TEXTS } from '@/lib/texts';
import { renderRoute } from '@/test/renderRoute';
import { StaffMaterials, type StaffMaterialsData } from './StaffMaterials';

vi.mock('@/lib/auth', async (orig) => ({
  ...(await orig<typeof import('@/lib/auth')>()),
  v1: vi.fn(),
}));
vi.mock('@/lib/attachmentUpload', () => ({ uploadAttachment: vi.fn() }));
import { v1 } from '@/lib/auth';
import { uploadAttachment } from '@/lib/attachmentUpload';

const T = TEXTS.materials;
const material: Material = {
  id: 'm1',
  title: '衛生の手引き',
  description: '',
  targetKinds: ['shop'],
  targetConditions: [],
  askConfirm: true,
  version: 1,
  file: { id: 'f1', name: 'eisei.pdf', kind: 'pdf', size: 2048 },
  updatedAt: '2026-12-29T01:00:00Z',
  targetCount: 2,
  confirmedCount: 1,
};
const year = { id: 'y1', number: 2, name: '2026年度', status: 'session', isCurrent: true } as const;
const open = (over: Partial<StaffMaterialsData> = {}) =>
  renderRoute('/staff/materials', {
    path: '/staff/materials',
    element: <StaffMaterials />,
    loaderData: {
      years: [year],
      year,
      items: [material],
      fields: [
        {
          kind: 'shop',
          key: 'food',
          title: '食品',
          options: [{ value: 'yes', label: '食品あり' }],
        },
      ],
      ...over,
    } satisfies StaffMaterialsData,
  });
const uploaded = (id: string) =>
  vi.mocked(uploadAttachment).mockResolvedValue({
    id,
    name: 'a.pdf',
    kind: 'pdf',
    size: 10,
    status: 'clean',
  } as Awaited<ReturnType<typeof uploadAttachment>>);
const pdf = new File(['%PDF'], 'a.pdf', { type: 'application/pdf' });
const calls = (method: string) => vi.mocked(v1).mock.calls.filter(([, m]) => m === method);

describe('資料の管理（SPEC-25）', () => {
  beforeEach(() => {
    vi.mocked(v1).mockReset();
    vi.mocked(v1).mockResolvedValue({
      material,
      versions: [],
      organizations: [
        { participationId: 'p2', name: 'たこ焼き', organizationName: '2B', confirmedBy: '' },
      ],
    });
  });

  it('ファイルと名前がそろうまで追加できない。種類が一つなら条件を付けられる', async () => {
    uploaded('new');
    open();
    await userEvent.click(await screen.findByRole('button', { name: T.add }));
    const dialog = within(await screen.findByRole('dialog'));
    const submit = dialog.getByRole('button', { name: T.addShort });
    expect(submit).toBeDisabled();
    expect(dialog.queryByText('食品')).toBeNull();
    await userEvent.type(dialog.getByLabelText(T.name), '搬入図');
    await userEvent.upload(dialog.getByLabelText(T.file), pdf);
    await dialog.findByText('a.pdf');
    await userEvent.click(dialog.getByRole('checkbox', { name: '展示' }));
    await userEvent.click(dialog.getByRole('checkbox', { name: '企画' }));
    await userEvent.click(dialog.getByRole('checkbox', { name: '食品あり' }));
    await userEvent.click(submit);
    await waitFor(() => expect(calls('POST')).toHaveLength(1));
    expect(calls('POST')[0]).toEqual([
      '/materials',
      'POST',
      {
        fiscalYearId: 'y1',
        title: '搬入図',
        description: '',
        targetKinds: ['shop'],
        targetConditions: [{ key: 'food', values: ['yes'] }],
        askConfirm: false,
        fileId: 'new',
        notify: true,
      },
    ]);
  });

  it('未確認の団体を出し、差し替えの前に確認が戻ることを示す', async () => {
    uploaded('v2');
    open();
    expect(await screen.findByText(T.confirmedCount(1, 2))).toBeInTheDocument();
    await userEvent.click(screen.getByRole('button', { name: /衛生の手引き/ }));
    expect(await screen.findByText('たこ焼き')).toBeInTheDocument();
    expect(screen.getByText(T.unconfirmed)).toBeInTheDocument();
    await userEvent.click(screen.getByRole('button', { name: T.replace }));
    const dialog = within(await screen.findByRole('dialog'));
    expect(dialog.getByText(T.confirmReset(1))).toBeInTheDocument();
    await userEvent.upload(dialog.getByLabelText(T.file), pdf);
    await dialog.findByText('a.pdf');
    await userEvent.click(dialog.getByRole('checkbox', { name: T.notify }));
    await userEvent.click(dialog.getByRole('button', { name: T.replace }));
    await waitFor(() =>
      expect(v1).toHaveBeenCalledWith('/materials/m1/versions', 'POST', {
        fileId: 'v2',
        notify: false,
      }),
    );
  });
});
