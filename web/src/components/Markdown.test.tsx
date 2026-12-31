// @vitest-environment jsdom
import { render, screen } from '@testing-library/react';
import { MemoryRouter } from 'react-router';
import { describe, expect, it } from 'vitest';
import { Markdown } from './Markdown';

const md = (text: string) =>
  render(
    <MemoryRouter>
      <Markdown text={text} />
    </MemoryRouter>,
  );

describe('お知らせの本文（Markdown）', () => {
  it('読み込むまでは素の文を出す', () => {
    md('**太字**');
    expect(screen.getByText('**太字**')).toBeInTheDocument();
  });

  it('太字・見出し（h3 以下）・箇条書きを出す', async () => {
    const { container } = md('# 見出し\n\n**太字**と\n\n- 一\n- 二');
    expect(await screen.findByText('太字')).toBeInTheDocument();
    expect(screen.getByText('太字').tagName).toBe('STRONG');
    expect(container.querySelector('h1')).toBeNull();
    expect(screen.getByText('見出し').tagName).toBe('H3');
    expect(container.querySelectorAll('li')).toHaveLength(2);
  });

  it('リンクは3種類の開き方になり、javascript: は文字だけになる', async () => {
    md(
      '[社内](/staff/map) [外](https://example.test/a) [連絡](mailto:a@example.test) [悪](javascript:alert(1))',
    );
    const inner = await screen.findByRole('link', { name: '社内' });
    expect(inner).toHaveAttribute('href', '/staff/map');
    const outer = screen.getByRole('link', { name: '外' });
    expect(outer).toHaveAttribute('target', '_blank');
    expect(outer).toHaveAttribute('rel', 'noopener noreferrer');
    expect(screen.getByRole('link', { name: '連絡' })).toHaveAttribute(
      'href',
      'mailto:a@example.test',
    );
    expect(screen.queryByRole('link', { name: '悪' })).toBeNull();
    expect(screen.getByText('悪')).toBeInTheDocument();
  });

  it('生の HTML は出さず、文字のまま出す', async () => {
    const { container } = md('<script>alert(1)</script>');
    expect(await screen.findByText('<script>alert(1)</script>')).toBeInTheDocument();
    expect(container.querySelector('script')).toBeNull();
  });

  it('改行はそのまま改行になり、画像は表示せずリンクにする', async () => {
    const { container } = md('一行目\n二行目 ![図](https://example.test/x.png)');
    expect(await screen.findByText(/一行目/)).toBeInTheDocument();
    expect(container.querySelector('br')).not.toBeNull();
    expect(container.querySelector('img')).toBeNull();
    expect(screen.getByRole('link', { name: '図' })).toHaveAttribute(
      'href',
      'https://example.test/x.png',
    );
  });

  it('表は枠の中で横に送れるようにする', async () => {
    const { container } = md('| a | b |\n| - | - |\n| 1 | 2 |');
    await screen.findByRole('table');
    expect(container.querySelector('table')?.parentElement).toHaveClass('overflow-x-auto');
  });
});
