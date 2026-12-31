import remarkCjkFriendly from 'remark-cjk-friendly';
import remarkCjkFriendlyGfmStrikethrough from 'remark-cjk-friendly-gfm-strikethrough';

/**
 * 日本語の文の中の強調（これは**「重要」**です）を、記号のまま残さず強調として読む拡張。
 * 表示（MarkdownBody）と編集（MarkdownVisual）で同じものを使い、見え方を揃える。
 */
export const CJK_PLUGINS = [remarkCjkFriendly, remarkCjkFriendlyGfmStrikethrough] as const;
