// @vitest-environment jsdom
import { TEXTS } from '@/lib/texts';
import { act, cleanup, fireEvent, render, screen, within } from '@testing-library/react';
import { useState } from 'react';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { ConfirmProvider } from '@/components/ConfirmDialog';
import { asNode, fieldsOf, setIn } from '@/lib/forms/schema';
import { FormContext, type FormCtx } from './FormContext';
import { FormFields } from './FormFields';
import { scrollToPointer } from './CommentsPanel';

type Data = Record<string, unknown>;

const schema = {
  type: 'object',
  properties: {
    suppliers: {
      type: 'array',
      title: '仕入先',
      items: {
        type: 'object',
        required: ['shop'],
        properties: {
          id: { type: 'string' },
          shop: { type: 'string', title: '店名' },
          date1: { type: 'string', format: 'date', title: '日付' },
          memo: { type: 'string', title: 'メモ' },
          extra: { type: 'string', title: '予備' },
          lines: {
            type: 'array',
            title: '明細',
            items: { type: 'object', properties: { qty: { type: 'string', title: '数量' } } },
          },
        },
      },
    },
  },
};

/** 画面の代わり: 値を持ち、部品に文脈を渡す（自動保存と同じく setAt で値を入れる） */
function Harness({
  initial,
  uiSchema = { suppliers: { 'ui:summary': ['shop', 'date1'] } },
  editable = true,
  errors = {},
  marked = new Set<string>(),
}: {
  initial: Data;
  uiSchema?: Data;
  editable?: boolean;
  errors?: Record<string, string>;
  marked?: Set<string>;
}) {
  const [data, setData] = useState<Data>(initial);
  const ctx: FormCtx = {
    data,
    editable,
    setAt: (path, value) => setData((cur) => setIn(cur, path, value) as Data),
    errors,
    marked,
    formVersionId: 'fv1',
  };
  const fields = fieldsOf(asNode(schema), uiSchema, data);
  return (
    <ConfirmProvider>
      <FormContext.Provider value={ctx}>
        <FormFields fields={fields} />
      </FormContext.Provider>
      <button type="button" onClick={() => setData((cur) => ({ ...cur, suppliers: [] }))}>
        外から消す
      </button>
      <output data-testid="data">{JSON.stringify(data)}</output>
    </ConfirmProvider>
  );
}

const stored = () => JSON.parse(screen.getByTestId('data').textContent ?? '{}') as Data;

beforeEach(() => {
  Element.prototype.scrollIntoView = vi.fn();
});
afterEach(cleanup);

const one = { suppliers: [{ id: 'r1', shop: '東店', date1: '2026-12-20' }] };

describe('表の行（要約の一覧と詳細）', () => {
  it('行は、表の名前と番号、要約の列（ui:summary の順）を出す', () => {
    render(<Harness initial={one} />);
    const row = screen.getByRole('button', { name: /仕入先 1/ });
    expect(within(row).getByText('店名: 東店')).toBeTruthy();
    expect(within(row).getByText('日付: 2026-12-20')).toBeTruthy();
    expect(within(row).queryByText(/メモ/)).toBeNull();
  });

  it('ui:summary がなければ、行の先頭3列（id を除く）を出す', () => {
    render(<Harness initial={one} uiSchema={{}} />);
    const row = screen.getByRole('button', { name: /仕入先 1/ });
    expect(within(row).getByText('店名: 東店')).toBeTruthy();
    expect(within(row).getByText('日付: 2026-12-20')).toBeTruthy();
    expect(within(row).getByText(`メモ: ${TEXTS.formFields.empty}`)).toBeTruthy();
    expect(within(row).queryByText(/予備/)).toBeNull();
  });

  it('行を開いて編集すると、値は入り、閉じたあとの要約にも出る', () => {
    render(<Harness initial={one} />);
    fireEvent.click(screen.getByRole('button', { name: /仕入先 1/ }));
    const dialog = screen.getByRole('dialog');
    fireEvent.change(within(dialog).getByLabelText(/^店名/), { target: { value: '西店' } });
    expect(stored().suppliers).toEqual([{ id: 'r1', shop: '西店', date1: '2026-12-20' }]);
    fireEvent.click(within(dialog).getByRole('button', { name: TEXTS.formFields.done }));
    expect(screen.getByRole('button', { name: /仕入先 1/ }).textContent).toContain('店名: 西店');
  });

  it('「追加」は行を足して、その行の詳細を開く。何も入れずに完了すると行を残さない', () => {
    render(<Harness initial={{ suppliers: [] }} />);
    fireEvent.click(screen.getByRole('button', { name: TEXTS.formFields.addRow('仕入先') }));
    expect(screen.getByRole('dialog').textContent).toContain('仕入先 1');
    expect(stored().suppliers).toHaveLength(1);
    fireEvent.click(screen.getByRole('button', { name: TEXTS.formFields.done }));
    expect(stored().suppliers).toEqual([]);
    expect(screen.queryByRole('dialog')).toBeNull();
  });

  it('値のある行を消すときは確認を出す。確認のあとで消える', async () => {
    render(<Harness initial={one} />);
    fireEvent.click(screen.getByRole('button', { name: /仕入先 1/ }));
    fireEvent.click(screen.getByRole('button', { name: TEXTS.formFields.removeRow }));
    const confirmDialog = await screen.findByRole('alertdialog');
    expect(within(confirmDialog).getByText(TEXTS.formFields.rowInputLost)).toBeTruthy();
    fireEvent.click(within(confirmDialog).getByRole('button', { name: TEXTS.common.erase }));
    await vi.waitFor(() => expect(stored().suppliers).toEqual([]));
  });

  it('前の行・次の行で移れる（行の id で追う）', () => {
    const two = {
      suppliers: [
        { id: 'a', shop: '一店' },
        { id: 'b', shop: '二店' },
      ],
    };
    render(<Harness initial={two} />);
    fireEvent.click(screen.getByRole('button', { name: /仕入先 1/ }));
    const dialog = screen.getByRole('dialog');
    expect(
      within(dialog)
        .getByRole('button', { name: TEXTS.formFields.previousRow })
        .hasAttribute('disabled'),
    ).toBe(true);
    fireEvent.click(within(dialog).getByRole('button', { name: TEXTS.formFields.nextRow }));
    expect(screen.getByRole('dialog').textContent).toContain('仕入先 2');
  });

  it('要修正の行は、要約で分かる。項目へ移ると、その行を開いて項目を出す', async () => {
    render(
      <Harness
        initial={{ suppliers: [{ id: 'r1', shop: '' }] }}
        errors={{ '/suppliers/0/shop': TEXTS.submission.enterValue }}
      />,
    );
    expect(screen.getByText(TEXTS.formFields.needsFix)).toBeTruthy();
    act(() => scrollToPointer('/suppliers/0/shop'));
    const dialog = await screen.findByRole('dialog');
    expect(within(dialog).getByText(TEXTS.submission.enterValue)).toBeTruthy();
  });

  it('必須の項目が空の行は「未入力あり」、コメントのある行は印を出す', () => {
    render(
      <Harness initial={{ suppliers: [{ id: 'r1' }] }} marked={new Set(['/suppliers/0/memo'])} />,
    );
    expect(screen.getByText(TEXTS.formFields.hasUnfilled)).toBeTruthy();
    expect(screen.getByText(TEXTS.formFields.hasComments)).toBeTruthy();
  });

  it('読み取りのときは、追加・削除を出さず、詳細は値の読み取りだけ', () => {
    render(<Harness initial={one} editable={false} />);
    expect(screen.queryByRole('button', { name: TEXTS.formFields.addRow('仕入先') })).toBeNull();
    fireEvent.click(screen.getByRole('button', { name: /仕入先 1/ }));
    const dialog = screen.getByRole('dialog');
    expect(within(dialog).queryByRole('textbox')).toBeNull();
    expect(within(dialog).queryByRole('button', { name: TEXTS.formFields.removeRow })).toBeNull();
    expect(within(dialog).getByText('東店')).toBeTruthy();
  });

  it('開いている行が、ほかの人の変更で消えたら閉じて知らせる', () => {
    render(<Harness initial={one} />);
    fireEvent.click(screen.getByRole('button', { name: /仕入先 1/ }));
    fireEvent.click(screen.getByText('外から消す'));
    expect(screen.queryByRole('dialog')).toBeNull();
    expect(screen.getByText(TEXTS.formFields.openRowRemoved)).toBeTruthy();
  });

  it('入れ子の表も、行の詳細の中で使える', () => {
    render(<Harness initial={{ suppliers: [{ id: 'r1', shop: '東店', lines: [] }] }} />);
    fireEvent.click(screen.getByRole('button', { name: /仕入先 1/ }));
    const dialog = screen.getByRole('dialog');
    fireEvent.click(within(dialog).getByRole('button', { name: TEXTS.formFields.addRow('明細') }));
    expect(stored().suppliers).toEqual([{ id: 'r1', shop: '東店', lines: [{}] }]);
  });
});
