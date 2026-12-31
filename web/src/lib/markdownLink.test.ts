// @vitest-environment jsdom
import { describe, expect, it } from 'vitest';
import { normalizeUrl } from './markdownLink';

describe('リンクの URL', () => {
  it('このアプリの URL はパスにする', () => {
    expect(normalizeUrl(` ${window.location.origin}/orgs/1?a=b#c `)).toBe('/orgs/1?a=b#c');
    expect(normalizeUrl('/inbox')).toBe('/inbox');
  });
  it('ほかのサイトとメールはそのまま。https:// の省略は補う', () => {
    expect(normalizeUrl('https://example.test/a')).toBe('https://example.test/a');
    expect(normalizeUrl('example.test/a')).toBe('https://example.test/a');
    expect(normalizeUrl('mailto:a@example.test')).toBe('mailto:a@example.test');
  });
  it('使えないものは null', () => {
    for (const s of [
      '',
      'javascript:alert(1)',
      'data:text/html,x',
      '//evil.test',
      '提出はこちら',
      'a b.test',
    ])
      expect(normalizeUrl(s)).toBeNull();
  });
});
