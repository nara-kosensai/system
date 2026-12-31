// @vitest-environment jsdom
import { TEXTS } from '@/lib/texts';
import { ConfirmProvider } from '@/components/ConfirmDialog';
import { ConflictError } from '@/lib/draftSaver';
import { reviewDraftApi, type ReviewDraft, type ReviewDraftList } from '@/lib/reviewDrafts';
import { render, screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { beforeEach, describe, expect, it, vi } from 'vitest';
import { ReviewDrafts } from './ReviewDrafts';

vi.mock('@/lib/reviewDrafts', async (orig) => {
  const actual = await orig<typeof import('@/lib/reviewDrafts')>();
  return {
    ...actual,
    reviewDraftApi: {
      list: vi.fn(),
      create: vi.fn(),
      update: vi.fn(),
      remove: vi.fn(),
      publish: vi.fn(),
    },
  };
});

const draft = (over: Partial<ReviewDraft> = {}): ReviewDraft => ({
  id: 'd1',
  kind: 'comment',
  pointer: '/score',
  body: '良い。さらに',
  version: 1,
  segments: [
    { text: '良い', personId: 'p1', name: '山田', mine: false },
    { text: '。さらに', personId: 'p2', name: '佐藤', mine: true },
  ],
  editors: [{ personId: 'p2', name: '佐藤', mine: true, at: '2026-01-01T00:00:00Z' }],
  createdAt: '2026-01-01T00:00:00Z',
  updatedAt: '2026-01-01T00:00:00Z',
  ...over,
});

const listOf = (...items: ReviewDraft[]): ReviewDraftList => ({
  canEdit: true,
  stagePosition: 1,
  items,
});

const props = () => ({
  submissionId: 's1',
  labelOf: (p: string) => `項目${p}`,
  target: null,
  onClearTarget: vi.fn(),
  refreshKey: 0,
  onPublished: vi.fn(),
  onStale: vi.fn(),
  onDirtyChange: vi.fn(),
});

const renderDrafts = (p = props()) => {
  const utils = render(
    <ConfirmProvider>
      <ReviewDrafts {...p} />
    </ConfirmProvider>,
  );
  return { ...utils, p };
};

beforeEach(() => {
  vi.clearAllMocks();
});

describe('審査の下書き（11-FR-37・38）', () => {
  it('書いた人ごとに分けて出し、凡例に名前を出す（「自分」も）', async () => {
    vi.mocked(reviewDraftApi.list).mockResolvedValue(listOf(draft()));
    const { container } = renderDrafts();
    const legend = within(await screen.findByRole('list', { name: TEXTS.reviewDrafts.author }));
    expect(legend.getByText('山田')).toBeTruthy();
    expect(legend.getByText(`佐藤${TEXTS.reviewDrafts.mine}`)).toBeTruthy();
    // 各部分に名前（title と読み上げ用）
    expect(container.querySelector('[title="山田"]')?.textContent).toContain('良い');
    expect(
      container.querySelector(`[title="佐藤${TEXTS.reviewDrafts.mine}"]`)?.textContent,
    ).toContain('。さらに');
    expect(
      screen.getByText(`${TEXTS.reviewDrafts.lastEditedBy} 佐藤${TEXTS.reviewDrafts.mine}`, {
        exact: false,
      }),
    ).toBeTruthy();
  });

  it('一人だけが書いたものは、凡例も色分けも出さない', async () => {
    vi.mocked(reviewDraftApi.list).mockResolvedValue(
      listOf(
        draft({
          segments: [{ text: '良い', personId: 'p1', name: '山田', mine: false }],
          body: '良い',
        }),
      ),
    );
    renderDrafts();
    await screen.findByText('良い');
    expect(screen.queryByRole('list', { name: TEXTS.reviewDrafts.author })).toBeNull();
  });

  it('保存で版が違えば、相手の今の文を出し、自分の文は残して選ばせる', async () => {
    vi.mocked(reviewDraftApi.list)
      .mockResolvedValueOnce(listOf(draft()))
      .mockResolvedValue(
        listOf(
          draft({
            version: 2,
            body: '相手の文',
            segments: [{ text: '相手の文', personId: 'p1', name: '山田', mine: false }],
          }),
        ),
      );
    vi.mocked(reviewDraftApi.update).mockRejectedValue(new ConflictError());
    renderDrafts();
    await userEvent.click(await screen.findByRole('button', { name: TEXTS.common.edit }));
    const box = screen.getByRole('textbox', { name: TEXTS.reviewDrafts.editDraft });
    await userEvent.clear(box);
    await userEvent.type(box, '自分の文');
    await userEvent.click(screen.getByRole('button', { name: TEXTS.common.save }));

    expect(await screen.findByRole('button', { name: TEXTS.reviewDrafts.loadTheirs })).toBeTruthy();
    expect(screen.getByText('相手の文')).toBeTruthy();
    expect(
      screen.getByRole<HTMLTextAreaElement>('textbox', { name: TEXTS.reviewDrafts.editDraft })
        .value,
    ).toBe('自分の文');
    // 読み込むと、相手の文に入れ替わる
    await userEvent.click(screen.getByRole('button', { name: TEXTS.reviewDrafts.loadTheirs }));
    await waitFor(() =>
      expect(
        screen.getByRole<HTMLTextAreaElement>('textbox', { name: TEXTS.reviewDrafts.editDraft })
          .value,
      ).toBe('相手の文'),
    );
  });

  it('編集中に相手が消しても、文は残して知らせる', async () => {
    vi.mocked(reviewDraftApi.list)
      .mockResolvedValueOnce(listOf(draft()))
      .mockResolvedValue(listOf());
    renderDrafts();
    await userEvent.click(await screen.findByRole('button', { name: TEXTS.common.edit }));
    await userEvent.type(
      screen.getByRole('textbox', { name: TEXTS.reviewDrafts.editDraft }),
      '追記',
    );
    // 次の取り直し（フォーカスが戻ったとき。jsdom は画面が隠れている扱いなので、見えている状態にする）
    Object.defineProperty(document, 'hidden', { configurable: true, value: false });
    window.dispatchEvent(new Event('focus'));
    expect(await screen.findByText(TEXTS.reviewDrafts.erasedByOther)).toBeTruthy();
    expect(
      screen.getByRole<HTMLTextAreaElement>('textbox', { name: TEXTS.reviewDrafts.editDraft })
        .value,
    ).toContain('追記');
  });

  it('未保存の編集があれば、親へ知らせる', async () => {
    vi.mocked(reviewDraftApi.list).mockResolvedValue(listOf(draft()));
    const { p } = renderDrafts();
    await userEvent.click(await screen.findByRole('button', { name: TEXTS.common.edit }));
    await userEvent.type(screen.getByRole('textbox', { name: TEXTS.reviewDrafts.editDraft }), '！');
    await waitFor(() => expect(p.onDirtyChange).toHaveBeenLastCalledWith(true));
  });

  it('今すぐ公開は確かめてから、版つきで送り、コメントの一覧を取り直させる', async () => {
    vi.mocked(reviewDraftApi.list).mockResolvedValue(listOf(draft({ version: 3 })));
    vi.mocked(reviewDraftApi.publish).mockResolvedValue(undefined);
    const { p } = renderDrafts();
    await userEvent.click(
      await screen.findByRole('button', { name: TEXTS.reviewDrafts.publishNow }),
    );
    const dialog = await screen.findByRole('alertdialog');
    await userEvent.click(within(dialog).getByRole('button', { name: TEXTS.common.publish }));
    await waitFor(() => expect(reviewDraftApi.publish).toHaveBeenCalledWith('d1', 3));
    expect(p.onPublished).toHaveBeenCalled();
  });

  it('判断の理由は段に一つ。理由として書くと、種類 reason で足す', async () => {
    vi.mocked(reviewDraftApi.list).mockResolvedValue(listOf());
    vi.mocked(reviewDraftApi.create).mockResolvedValue(draft({ kind: 'reason' }));
    renderDrafts();
    await userEvent.click(
      await screen.findByRole('checkbox', { name: TEXTS.reviewDrafts.reasonToggle }),
    );
    await userEvent.type(
      screen.getByRole('textbox', { name: TEXTS.reviewDrafts.draftContent }),
      '理由です',
    );
    await userEvent.click(screen.getByRole('button', { name: TEXTS.reviewDrafts.addDraft }));
    await waitFor(() =>
      expect(reviewDraftApi.create).toHaveBeenCalledWith('s1', {
        kind: 'reason',
        body: '理由です',
      }),
    );
  });

  it('段が終わっていれば読み直させる。書きかけの文があれば、消さずに知らせる', async () => {
    const over = { canEdit: false, stagePosition: 1, items: [] };
    vi.mocked(reviewDraftApi.list).mockResolvedValueOnce(listOf()).mockResolvedValue(over);
    const { p } = renderDrafts();
    await screen.findByText(TEXTS.reviewDrafts.noDrafts);
    const box = screen.getByRole<HTMLTextAreaElement>('textbox', {
      name: TEXTS.reviewDrafts.draftContent,
    });
    await userEvent.type(box, '書きかけ');
    window.dispatchEvent(new Event('focus'));
    expect(await screen.findByText(TEXTS.review.stageEnded)).toBeTruthy();
    expect(box.value).toBe('書きかけ');
    expect(p.onStale).not.toHaveBeenCalled();
    await userEvent.clear(box);
    window.dispatchEvent(new Event('focus'));
    await waitFor(() => expect(p.onStale).toHaveBeenCalled());
  });
});
