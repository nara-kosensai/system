const HOLD = 0xe000;

/**
 * Markdown の本文を、一覧に出す一行の文にする（記号を外す）。
 * snake_case や URL の _ は強調と見なさない（前後が文字・/ のときは残す）。
 */
export function markdownText(md: string): string {
  let s = md.replace(/\r\n?/g, '\n');
  // \ を付けた記号は、記号として読まないよう、先に仮の文字（私用領域）に置き換える。行末の \ は改行
  s = s.replace(/&#x20;/g, ' ').replace(/\\$/gm, '');
  s = s.replace(/\\([!-/:-@[-`{-~])/g, (_, c: string) =>
    String.fromCharCode(HOLD + c.charCodeAt(0)),
  );
  // コードの囲み（```）の行は外し、中の文は残す
  s = s.replace(/^\s*(```|~~~).*$/gm, '');
  // 画像は代わりの文、リンクは文字だけ
  s = s.replace(/!\[([^\]]*)\]\([^)]*\)/g, '$1');
  s = s.replace(/\[([^\]]*)\]\([^)]*\)/g, '$1');
  // 自動リンクの <...> は外す
  s = s.replace(/<((?:https?|mailto|tel):[^>\s]+)>/g, '$1');
  // 行の頭の記号（見出し・引用・箇条書き・番号）
  s = s.replace(/^\s{0,3}#{1,6}\s+/gm, '');
  s = s.replace(/^\s*>\s?/gm, '');
  s = s.replace(/^\s*(?:[-*+]|\d+[.)])\s+/gm, '');
  s = s.replace(/^\s*(?:[-*_]\s*){3,}$/gm, '');
  // 表: 区切りの行（|---|---|）は外し、| で囲んだ行は空白で区切る
  s = s.replace(/^[^\S\n]*\|?(?:[^\S\n]*:?-+:?[^\S\n]*\|)+[^\S\n]*(?::?-+:?)?[^\S\n]*$/gm, '');
  s = s.replace(/^[^\S\n]*\|(.*)\|[^\S\n]*$/gm, (_, row: string) =>
    row
      .split('|')
      .map((c) => c.trim())
      .join(' '),
  );
  // 強調・取り消し線・コードの記号（前後が文字のときの _ は残す）
  s = s.replace(/`([^`\n]+)`/g, '$1');
  s = s.replace(/~~([^~\n]+)~~/g, '$1');
  s = s.replace(/\*{1,3}([^*\n]+?)\*{1,3}/g, '$1');
  s = s.replace(/(^|[^\p{L}\p{N}_/])_{1,3}([^_\n]+?)_{1,3}(?![\p{L}\p{N}_/])/gu, '$1$2');
  s = s.replace(/[\uE000-\uE07F]/g, (c) => String.fromCharCode(c.charCodeAt(0) - HOLD));
  return s
    .split('\n')
    .map((l) => l.trim())
    .filter(Boolean)
    .join(' ');
}
