// @vitest-environment jsdom
import { TEXTS } from '@/lib/texts';
import { screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { beforeEach, describe, expect, it, vi } from 'vitest';
import { renderRoute } from '../../test/renderRoute';
import { at, setupData } from './fixtures';
import { ShiftPost } from './ShiftPost';

vi.mock('../../api', async (orig) => ({
  ...(await orig<typeof import('../../api')>()),
  postApi: { create: vi.fn(), update: vi.fn(), remove: vi.fn() },
  slotApi: { create: vi.fn(), update: vi.fn(), remove: vi.fn(), generate: vi.fn() },
}));
import { postApi, slotApi } from '../../api';

function open(path: string) {
  return renderRoute(
    path,
    {
      path: '/admin/shifts/setup/posts/:postId',
      element: <ShiftPost />,
      loaderData: setupData,
    },
    [{ path: '/admin/shifts/setup', element: <p>準備の画面</p> }],
  );
}

beforeEach(() => {
  localStorage.clear();
  for (const f of Object.values(slotApi))
    vi.mocked(f)
      .mockReset()
      .mockResolvedValue({} as never);
  vi.mocked(postApi.create)
    .mockReset()
    .mockResolvedValue({} as never);
  vi.mocked(postApi.update)
    .mockReset()
    .mockResolvedValue({} as never);
  vi.mocked(postApi.remove)
    .mockReset()
    .mockResolvedValue({} as never);
});

describe('持ち場を開いた画面', () => {
  it('既存の持ち場を、いまの内容で開く', async () => {
    open('/admin/shifts/setup/posts/11?tab=settings');
    expect(await screen.findByRole('heading', { name: '調理' })).toBeInTheDocument();
    expect(screen.getByLabelText(TEXTS.common.name)).toHaveValue('調理');
    expect(screen.getByText('模擬店部')).toBeInTheDocument();
    // 一部の人 → その部門の所属者だけが候補に出る
    expect(screen.getByRole('checkbox', { name: /佐藤/ })).toBeChecked();
    expect(screen.getByRole('checkbox', { name: /鈴木/ })).not.toBeChecked();
    expect(screen.queryByRole('checkbox', { name: /山田/ })).not.toBeInTheDocument();
  });

  it('名前を変えて保存すると update が呼ばれ、準備に戻る', async () => {
    open('/admin/shifts/setup/posts/10?tab=settings');
    const name = await screen.findByLabelText(TEXTS.common.name);
    await userEvent.clear(name);
    await userEvent.type(name, '総合受付');
    await userEvent.click(screen.getByRole('button', { name: TEXTS.common.save }));
    await waitFor(() =>
      expect(postApi.update).toHaveBeenCalledWith(10, {
        name: '総合受付',
        restricted: false,
        memberIds: [],
        sharedDepartmentIds: [],
      }),
    );
    expect(await screen.findByText('準備の画面')).toBeInTheDocument();
  });

  it('新規作成は、?dept= の部門に create する', async () => {
    open('/admin/shifts/setup/posts/new?dept=2');
    expect(
      await screen.findByRole('heading', { name: TEXTS.shiftPost.addPost }),
    ).toBeInTheDocument();
    expect(screen.getByText('模擬店部')).toBeInTheDocument();
    await userEvent.type(screen.getByLabelText(TEXTS.common.name), '洗い場');
    await userEvent.click(screen.getByRole('button', { name: TEXTS.common.save }));
    await waitFor(() =>
      expect(postApi.create).toHaveBeenCalledWith(2, {
        name: '洗い場',
        restricted: false,
        memberIds: [],
        sharedDepartmentIds: [],
      }),
    );
    expect(postApi.update).not.toHaveBeenCalled();
    expect(
      screen.queryByRole('button', { name: TEXTS.shiftPost.removePost }),
    ).not.toBeInTheDocument();
  });

  it('「一部の人」で誰も選ばないと保存できない', async () => {
    open('/admin/shifts/setup/posts/new?dept=1');
    await userEvent.type(await screen.findByLabelText(TEXTS.common.name), '係');
    await userEvent.click(screen.getByRole('button', { name: TEXTS.shiftSetup.someone }));
    await userEvent.click(screen.getByRole('button', { name: TEXTS.common.save }));
    expect(await screen.findByText(TEXTS.shiftSetup.selectOne)).toBeInTheDocument();
    expect(postApi.create).not.toHaveBeenCalled();

    await userEvent.click(screen.getByRole('checkbox', { name: /山田/ }));
    await userEvent.click(screen.getByRole('button', { name: TEXTS.common.save }));
    await waitFor(() =>
      expect(postApi.create).toHaveBeenCalledWith(1, {
        name: '係',
        restricted: true,
        memberIds: [100],
        sharedDepartmentIds: [],
      }),
    );
  });

  it('「誰でも」に戻すと、選んでいた人は送らない', async () => {
    open('/admin/shifts/setup/posts/11?tab=settings');
    await screen.findByLabelText(TEXTS.common.name);
    await userEvent.click(screen.getByRole('button', { name: TEXTS.shiftSetup.anyone }));
    await userEvent.click(screen.getByRole('button', { name: TEXTS.common.save }));
    await waitFor(() =>
      expect(postApi.update).toHaveBeenCalledWith(11, {
        name: '調理',
        restricted: false,
        memberIds: [],
        sharedDepartmentIds: [],
      }),
    );
  });

  it('合同にする部門を選ぶと、その部門の人もメンバーの候補になり、合同の部門として保存する', async () => {
    open('/admin/shifts/setup/posts/11?tab=settings');
    await screen.findByLabelText(TEXTS.common.name);
    expect(screen.queryByRole('checkbox', { name: /山田/ })).not.toBeInTheDocument();
    await userEvent.click(screen.getByRole('checkbox', { name: '総務部' }));
    await userEvent.click(screen.getByRole('checkbox', { name: /山田/ }));
    await userEvent.click(screen.getByRole('button', { name: TEXTS.common.save }));
    await waitFor(() =>
      expect(postApi.update).toHaveBeenCalledWith(11, {
        name: '調理',
        restricted: true,
        memberIds: [101, 100],
        sharedDepartmentIds: [1],
      }),
    );
  });

  it('削除は確認ダイアログで「削除」を選んだときだけ行い、準備に戻る', async () => {
    open('/admin/shifts/setup/posts/10?tab=settings');
    await userEvent.click(await screen.findByRole('button', { name: TEXTS.shiftPost.removePost }));
    expect(await screen.findByText(TEXTS.shiftPost.deleteConfirm)).toBeInTheDocument();
    expect(postApi.remove).not.toHaveBeenCalled();
    const dialog = await screen.findByRole('alertdialog');
    await userEvent.click(within(dialog).getByRole('button', { name: TEXTS.common.delete }));
    await waitFor(() => expect(postApi.remove).toHaveBeenCalledWith(10));
    expect(await screen.findByText('準備の画面')).toBeInTheDocument();
  });

  it('保存に失敗したらエラーを出し、画面に残る', async () => {
    vi.mocked(postApi.update).mockRejectedValue(new Error('保存に失敗しました (500)'));
    open('/admin/shifts/setup/posts/10?tab=settings');
    await screen.findByLabelText(TEXTS.common.name);
    await userEvent.click(screen.getByRole('button', { name: TEXTS.common.save }));
    expect(await screen.findByText('保存に失敗しました (500)')).toBeInTheDocument();
    expect(screen.queryByText('準備の画面')).not.toBeInTheDocument();
  });

  it('存在しない持ち場は、見つからない旨と戻るリンクを出す', async () => {
    open('/admin/shifts/setup/posts/999');
    expect(await screen.findByText(TEXTS.shiftPost.notFound)).toBeInTheDocument();
    expect(screen.getByRole('link', { name: TEXTS.shiftSetup.backToSetup })).toHaveAttribute(
      'href',
      '/admin/shifts/setup',
    );
  });

  it('追加した持ち場をそのまま開き、続けて枠を作れる', async () => {
    vi.mocked(postApi.create).mockResolvedValue({ id: 12 } as never);
    open('/admin/shifts/setup/posts/new?dept=1');
    await userEvent.type(await screen.findByLabelText(TEXTS.common.name), '本部');
    await userEvent.click(screen.getByRole('button', { name: TEXTS.common.save }));
    expect(
      await screen.findByRole('button', { name: TEXTS.shiftPost.createMany }),
    ).toBeInTheDocument();
  });

  it('枠を日ごとに並べ、押すと直せる', async () => {
    open('/admin/shifts/setup/posts/10');
    await userEvent.click(await screen.findByRole('button', { name: /11:00–13:00/ }));
    const dialog = await screen.findByRole('dialog');
    const min = within(dialog).getByLabelText(TEXTS.shiftPost.minCount);
    await userEvent.clear(min);
    await userEvent.type(min, '4');
    await userEvent.click(within(dialog).getByRole('button', { name: TEXTS.common.save }));
    await waitFor(() =>
      expect(slotApi.update).toHaveBeenCalledWith(2, {
        startsAt: at('2026-11-07', '11:00'),
        endsAt: at('2026-11-07', '13:00'),
        minPeople: 4,
        maxPeople: 4,
      }),
    );
  });

  it('枠の追加は、その日の最後の枠の続きから始まる', async () => {
    open('/admin/shifts/setup/posts/10');
    await userEvent.click(await screen.findByRole('button', { name: TEXTS.shiftPost.slot }));
    const dialog = await screen.findByRole('dialog');
    expect(within(dialog).getByLabelText(TEXTS.common.start)).toHaveValue('13:00');
    await userEvent.click(within(dialog).getByRole('button', { name: TEXTS.common.save }));
    await waitFor(() =>
      expect(slotApi.create).toHaveBeenCalledWith(10, {
        startsAt: at('2026-11-07', '13:00'),
        endsAt: at('2026-11-07', '15:00'),
        minPeople: 3,
        maxPeople: 4,
      }),
    );
  });

  it('日程にない日の枠も見つけられる', async () => {
    open('/admin/shifts/setup/posts/10?day=2026-11-09');
    expect(await screen.findByText(TEXTS.shiftPost.notInSchedule)).toBeInTheDocument();
    expect(
      screen.getByRole('button', {
        name: (name) => name.startsWith('09:00–10:00') && name.includes(TEXTS.shiftSetup.offDay),
      }),
    ).toBeInTheDocument();
  });
});
