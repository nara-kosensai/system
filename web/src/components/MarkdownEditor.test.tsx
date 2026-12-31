// @vitest-environment jsdom
import { cleanup, fireEvent, render, screen, waitFor, within } from '@testing-library/react';
import { useState } from 'react';
import { MemoryRouter } from 'react-router';
import { afterEach, describe, expect, it, vi } from 'vitest';
import { TEXTS } from '@/lib/texts';
import { MarkdownEditor } from './MarkdownEditor';

const T = TEXTS.markdownEditor;

// jsdom には、文字の位置を測る機能がない
Range.prototype.getClientRects = () => [] as unknown as DOMRectList;
Range.prototype.getBoundingClientRect = () => new DOMRect();
document.elementFromPoint = () => null;

const open = (start: string) => {
  const changed = vi.fn<(v: string) => void>();
  function Host() {
    const [value, setValue] = useState(start);
    return (
      <MemoryRouter>
        <MarkdownEditor
          label="本文"
          value={value}
          onChange={(v) => {
            changed(v);
            setValue(v);
          }}
        />
        <button onClick={() => setValue('')}>空にする</button>
      </MemoryRouter>
    );
  }
  render(<Host />);
  return changed;
};
const editor = () => screen.findByRole('textbox', { name: '本文' }, { timeout: 5000 });
const selectAll = (el: HTMLElement) => {
  el.focus();
  document.getSelection()!.selectAllChildren(el);
  fireEvent(document, new Event('selectionchange'));
};
const last = (f: ReturnType<typeof open>) => f.mock.lastCall?.[0];

describe('Markdown の編集', () => {
  afterEach(() => {
    cleanup();
    localStorage.clear();
  });

  it('見たままで開くだけでは、本文を書き換えない', async () => {
    const text = '* a\n* b\n\n![図](https://x.test/a.png) <b>x</b>\n\nこれは**「重要」**です';
    const changed = open(text);
    const el = await editor();
    expect(within(el).getByText('「重要」').tagName).toBe('STRONG');
    expect(changed).not.toHaveBeenCalled();
    fireEvent.click(screen.getByRole('tab', { name: T.markdown }));
    expect(await editor()).toHaveValue(text);
  });

  it('太字・見出しのボタンが Markdown になる', async () => {
    const changed = open('「集合」');
    const el = await editor();
    selectAll(el);
    fireEvent.click(screen.getByRole('button', { name: T.bold }));
    await waitFor(() => expect(last(changed)).toBe('**「集合」**'));
    expect(screen.getByRole('button', { name: T.bold })).toHaveAttribute('aria-pressed', 'true');
    fireEvent.click(screen.getByRole('button', { name: T.bold }));
    fireEvent.click(screen.getByRole('button', { name: T.heading }));
    await waitFor(() => expect(last(changed)).toBe('## 「集合」'));
    fireEvent.click(screen.getByRole('button', { name: T.heading }));
    await waitFor(() => expect(last(changed)).toBe('「集合」'));
  });

  it('選んだ文字にリンクを付け、危ない URL は断る', async () => {
    const changed = open('提出');
    selectAll(await editor());
    fireEvent.click(screen.getByRole('button', { name: T.link }));
    const url = await screen.findByLabelText(T.linkUrl);
    fireEvent.change(url, { target: { value: 'javascript:alert(1)' } });
    fireEvent.click(screen.getByRole('button', { name: T.linkApply }));
    expect(screen.getByRole('alert')).toHaveTextContent(T.linkBad);
    expect(changed).not.toHaveBeenCalled();
    fireEvent.change(url, { target: { value: `${window.location.origin}/inbox` } });
    fireEvent.click(screen.getByRole('button', { name: T.linkApply }));
    await waitFor(() => expect(last(changed)).toBe('[提出](/inbox)'));
  });

  it('表を入れ、行を足し、消せる', async () => {
    const changed = open('');
    await editor();
    fireEvent.click(screen.getByRole('button', { name: T.table }));
    await waitFor(() => expect(last(changed)).toMatch(/^\|.*\|\n\| *:?-+ *\| *:?-+ *\|\n/));
    const rows = last(changed)!.split('\n').length;
    expect(screen.getByRole('button', { name: T.deleteRow })).toBeDisabled();
    fireEvent.click(screen.getByRole('button', { name: T.addRow }));
    await waitFor(() => expect(last(changed)!.split('\n')).toHaveLength(rows + 1));
    expect(last(changed)).not.toContain('<br');
    fireEvent.click(screen.getByRole('button', { name: T.deleteTable }));
    await waitFor(() => expect(last(changed)).toBe(''));
  });

  it('外から空にすると、編集の中身も空になる', async () => {
    const changed = open('消える文');
    const el = await editor();
    fireEvent.click(screen.getByRole('button', { name: '空にする' }));
    await waitFor(() => expect(el).not.toHaveTextContent('消える文'));
    expect(changed).not.toHaveBeenCalled();
  });

  it('Markdown では、書いたものがすぐ横に出る。選んだ書き方は次も使う', async () => {
    open('');
    fireEvent.click(await screen.findByRole('tab', { name: T.markdown }));
    fireEvent.change(await editor(), { target: { value: '**太字**' } });
    const preview = within(screen.getByRole('region', { name: T.preview }));
    expect((await preview.findByText('太字')).tagName).toBe('STRONG');
    cleanup();
    open('x');
    expect(await editor()).toHaveValue('x');
  });
});
