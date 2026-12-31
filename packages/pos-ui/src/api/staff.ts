/**
 * 店舗側（委員会・店長・担当）だけが使う API（自分の情報・担当の候補・お知らせ）。
 * 来場者の画面（/m）の読み込みに入らないよう、api/pos.ts とは分けている。
 */
import { api, call, type MemberCandidate, type Notice, type PosMe } from './client';

/** 自分（Kosensai ID の人）。名前・委員会か・担当の店舗。ヘッダーと店舗の一覧はこれを使う */
export const getPosMe = () => call<PosMe>(api.GET('/pos/me'));

/** 担当の候補（参加の所属の人を、名前・ふりがな・学籍番号で探す）。店長・委員会だけ。q が空なら候補なし */
export const listMemberCandidates = (shopId: string, q: string) =>
  call<{ items: MemberCandidate[] }>(
    api.GET('/pos/shops/{shopId}/member-candidates', {
      params: { path: { shopId }, query: { q } },
    }),
  ).then((r) => r.items);

/** 店舗のお知らせ（自分の未読の数つき） */
export const listNotices = (shopId: string) =>
  call<{ items: Notice[]; unread: number }>(
    api.GET('/pos/shops/{shopId}/notices', { params: { path: { shopId } } }),
  );

/** お知らせを送る（委員会だけ）。担当の人の受信箱に入る */
export const sendNotice = (shopId: string, title: string, body: string) =>
  call<Notice>(
    api.POST('/pos/shops/{shopId}/notices', {
      params: { path: { shopId } },
      body: { title, body },
    }),
  );

export const markNoticeRead = (shopId: string, noticeId: string) =>
  call<void>(
    api.POST('/pos/shops/{shopId}/notices/{noticeId}/read', {
      params: { path: { shopId, noticeId } },
    }),
  );
