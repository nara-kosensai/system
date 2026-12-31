/**
 * 今動いている画面のリビジョン。ビルドのときに VITE_REVISION で入れる（services/system/Dockerfile の VERSION。
 * 本番ではイメージのタグ＝コミットの SHA と同じ）。手元の開発では dev。
 */
export const REVISION = (import.meta.env.VITE_REVISION as string | undefined) || 'dev';
