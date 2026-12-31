import { describe, expect, it } from 'vitest';
import { markdownText } from './markdownText';

describe('一覧用の一行の文', () => {
  it('強調・見出し・引用・箇条書きの記号を外す', () => {
    expect(markdownText('# 集合\n> **重要**です\n- 8時に *集合*')).toBe('集合 重要です 8時に 集合');
    expect(markdownText('~~取消~~ と `コード`')).toBe('取消 と コード');
  });
  it('リンクと画像は文字だけにする', () => {
    expect(
      markdownText('[詳しく](https://example.test/a)を見て ![図](https://example.test/x.png)'),
    ).toBe('詳しくを見て 図');
  });
  it('snake_case と URL の _ は壊さない', () => {
    expect(markdownText('user_name と https://example.test/a_b_c/_x_/y')).toBe(
      'user_name と https://example.test/a_b_c/_x_/y',
    );
    expect(markdownText('_強調_ と __太字__')).toBe('強調 と 太字');
  });
  it('改行は空白にし、空の行は詰める', () => {
    expect(markdownText('一行目\n\n  二行目  \n')).toBe('一行目 二行目');
    expect(markdownText('')).toBe('');
  });
  it('エスケープした記号は記号として残す', () => {
    expect(markdownText('\\*は記号')).toBe('*は記号');
    expect(markdownText('2\\*3\\*4 と 1\\. と https\\://a.test\\\n次')).toBe(
      '2*3*4 と 1. と https://a.test 次',
    );
  });

  it('表は区切りの行を外し、中の文だけ残す', () => {
    expect(markdownText('| 時間 | 内容 |\n|---|:-:|\n| 13:00 | 受付 |')).toBe(
      '時間 内容 13:00 受付',
    );
    expect(markdownText('A | B')).toBe('A | B');
  });
});
