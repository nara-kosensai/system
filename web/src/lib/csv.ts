/**
 * CSV の1セルにする。引用符で囲み、中の引用符は二重にする。
 * 先頭が = + - @ タブ 改行 の値は、表計算ソフトで数式として実行されるのを防ぐため、先頭に ' を付ける。
 */
export const csvCell = (v: string) => {
  const safe = /^[=+\-@\t\r]/.test(v) ? `'${v}` : v;
  return `"${safe.replace(/"/g, '""')}"`;
};
