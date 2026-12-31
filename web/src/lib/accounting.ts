/** 会計の予算の API（計画書「予算の管理」）。権限の確かめはサーバーがする。画面は見せる範囲を受け取るだけ */
import type { components } from '@/lib/api/schema';
import { v1 } from '@/lib/auth';
import { TEXTS } from '@/lib/texts';

export type AccountingBudget = components['schemas']['AccountingBudget'];
export type AccountingSourceBudget = components['schemas']['AccountingSourceBudget'];
export type AccountingDeptBudget = components['schemas']['AccountingDeptBudget'];
export type AccountingMovement = components['schemas']['AccountingMovement'];
export type AccountingSource = AccountingSourceBudget['source'];

/** 既定の財源（学生会の委員会費・予備費、後援会援助金）。名前はサーバーの /accounting/me の sources から出す */
export const DEFAULT_SOURCE_IDS = ['committee_fee', 'reserve', 'sponsor_aid'] as const;

/** 任意の名前の財源（協賛など）か。既定の3つ以外 */
export const isCustomSource = (id: string) =>
  !(DEFAULT_SOURCE_IDS as readonly string[]).includes(id);

/** 財源の名前と id（/accounting/me の sources の1行） */
export type SourceName = { source: string; name: string };

/** 財源の名前。見つからない財源は id を出さず「不明な財源」 */
export function sourceName(sources: SourceName[], id: string): string {
  return sources.find((s) => s.source === id)?.name ?? TEXTS.accounting.unknownSource;
}

const q = (fy: string) => `fiscalYearId=${encodeURIComponent(fy)}`;

export const accountingApi = {
  budget: (fy: string) => v1<AccountingBudget>(`/accounting/budget?${q(fy)}`),
  setSourceTotal: (fy: string, source: AccountingSource, totalYen: number) =>
    v1<void>(`/accounting/budget/sources/${source}`, 'PUT', { fiscalYearId: fy, totalYen }),
  /** 財源の総額と名前をまとめて決める（1回の保存）。任意の財源は source を省いて作る */
  putSources: (
    fy: string,
    body: {
      items: { source?: string; name?: string; totalYen: number }[];
      remove?: string[];
    },
  ) => v1<void>('/accounting/budget/sources', 'PUT', { fiscalYearId: fy, ...body }),
  allocate: (body: {
    fiscalYearId: string;
    source: AccountingSource;
    deptId: string;
    amountYen: number;
    reason?: string;
  }) => v1<{ id: string }>('/accounting/budget/allocations', 'POST', body),
  transfer: (body: {
    fiscalYearId: string;
    source: AccountingSource;
    fromDeptId: string;
    toDeptId: string;
    amountYen: number;
    reason?: string;
  }) => v1<{ id: string }>('/accounting/budget/transfers', 'POST', body),
  reverse: (fy: string, id: string) =>
    v1<{ id: string }>(
      `/accounting/budget/transfers/${encodeURIComponent(id)}/reverse?${q(fy)}`,
      'POST',
    ),
  spend: (body: {
    fiscalYearId: string;
    source: AccountingSource;
    deptId: string;
    amountYen: number;
  }) => v1<{ id: string }>('/accounting/budget/spends', 'POST', body),
  me: (fy: string) => v1<AccountingMe>(`/accounting/me?${q(fy)}`),
  requests: (fy: string) =>
    v1<AccountingTransferRequestList>(`/accounting/budget/transfer-requests?${q(fy)}`),
  requestTransfer: (body: {
    fiscalYearId: string;
    source: AccountingSource;
    fromDeptId: string;
    toDeptId: string;
    amountYen: number;
    reason?: string;
  }) => v1<{ id: string }>('/accounting/budget/transfer-requests', 'POST', body),
  acceptRequest: (fy: string, id: string) =>
    v1<void>(
      `/accounting/budget/transfer-requests/${encodeURIComponent(id)}/accept?${q(fy)}`,
      'POST',
    ),
  declineRequest: (fy: string, id: string) =>
    v1<void>(
      `/accounting/budget/transfer-requests/${encodeURIComponent(id)}/decline?${q(fy)}`,
      'POST',
    ),
  reduce: (body: {
    fiscalYearId: string;
    source: AccountingSource;
    deptId: string;
    amountYen: number;
    reason?: string;
  }) => v1<{ id: string }>('/accounting/budget/reductions', 'POST', body),
  staff: (fy: string) => v1<AccountingStaffList>(`/accounting/staff?${q(fy)}`),
  addStaff: (fy: string, personId: string) =>
    v1<void>('/accounting/staff', 'POST', { fiscalYearId: fy, personId }),
  removeStaff: (fy: string, personId: string) =>
    v1<void>(`/accounting/staff/${encodeURIComponent(personId)}?${q(fy)}`, 'DELETE'),
};

export type AccountingReceiptList = components['schemas']['AccountingReceiptList'];
export type AccountingReceipt = components['schemas']['AccountingReceiptItem'];
export type AccountingAdvanceList = components['schemas']['AccountingAdvanceList'];
export type AccountingReceiptCreate = components['schemas']['AccountingReceiptCreate'];

export type AccountingCashFundList = components['schemas']['AccountingCashFundList'];

/** 後援会から受け取った現金（会計の担当・管理者だけ） */
export const cashFundApi = {
  list: (fy: string) => v1<AccountingCashFundList>(`/accounting/cash-funds?${q(fy)}`),
  record: (fy: string, body: { deptId: string; amountYen: number; receivedOn: string }) =>
    v1<void>(`/accounting/cash-funds/receipts?${q(fy)}`, 'POST', body),
  /** 様式2（支出依頼書）の Excel。受け取った額・使った額・戻入額だけ入る */
  formUrl: (fy: string, deptId: string) => `/api/v1/accounting/cash-funds/${deptId}/form?${q(fy)}`,
  /** 様式1・3 の空の Excel（3シート。記入しない） */
  blankFormUrl: (fy: string) => `/api/v1/accounting/yokarikin-form/blank?${q(fy)}`,
  /** 精算: 戻す額は受け取った − 確定した領収書の合計（サーバーが決める）。記録したら変えられない */
  settle: (fy: string, deptId: string, returnedOn: string) =>
    v1<void>(`/accounting/cash-funds/${deptId}/settle?${q(fy)}`, 'POST', { returnedOn }),
};

export type AccountingSubmissionList = components['schemas']['AccountingSubmissionList'];
export type AccountingSubmissionItem = components['schemas']['AccountingSubmissionItem'];
export type AccountingSubmissionCandidate = components['schemas']['AccountingSubmissionCandidate'];
export type AccountingSubmissionDetail = components['schemas']['AccountingSubmissionDetail'];

/** 提出（領収書を選んで1回にまとめ、明細書と立替者ごとの金額を出す）。会計の担当・管理者だけ */
export type AccountingClosing = components['schemas']['AccountingClosing'];

/** 決算: 財源と部署ごとの予算・実績・差。出力は Excel と PDF のリンク */
export const closingApi = {
  get: (fy: string) => v1<AccountingClosing>(`/accounting/closing?${q(fy)}`),
  spendsUrl: (fy: string) => `/api/v1/accounting/closing/spends?${q(fy)}`,
  pdfUrl: (fy: string) => `/api/v1/accounting/closing/pdf?${q(fy)}`,
};

export const submissionApi = {
  candidates: (fy: string) =>
    v1<{ items: AccountingSubmissionCandidate[] }>(`/accounting/submissions/candidates?${q(fy)}`),
  list: (fy: string) => v1<AccountingSubmissionList>(`/accounting/submissions?${q(fy)}`),
  create: (fy: string, body: { title: string; payOn: string; receiptIds: string[] }) =>
    v1<{ id: string }>(`/accounting/submissions?${q(fy)}`, 'POST', body),
  get: (fy: string, id: string) =>
    v1<AccountingSubmissionDetail>(`/accounting/submissions/${id}?${q(fy)}`),
  /** 作成中の提出を変える（記録ずみは変えられない） */
  update: (fy: string, id: string, body: { title: string; payOn: string; receiptIds: string[] }) =>
    v1<void>(`/accounting/submissions/${id}?${q(fy)}`, 'PUT', body),
  record: (fy: string, id: string) =>
    v1<void>(`/accounting/submissions/${id}/record?${q(fy)}`, 'POST'),
  statementUrl: (fy: string, id: string) =>
    `/api/v1/accounting/submissions/${id}/statement?${q(fy)}`,
  payeeAmountsUrl: (fy: string, id: string) =>
    `/api/v1/accounting/submissions/${id}/payee-amounts?${q(fy)}`,
  slipCopyUrl: (fy: string, id: string) =>
    `/api/v1/accounting/submissions/${id}/slip-copy?${q(fy)}`,
  numberedReceiptsUrl: (fy: string, id: string) =>
    `/api/v1/accounting/submissions/${id}/numbered-receipts?${q(fy)}`,
};

/** 立替えた人ごとの合計（会計の担当・管理者だけ） */
export const advanceApi = {
  list: (fy: string) =>
    v1<components['schemas']['AccountingAdvanceList']>(`/accounting/advances?${q(fy)}`),
};

export const receiptApi = {
  pdfUrl: (fy: string, id: string) =>
    `/api/v1/accounting/receipts/${encodeURIComponent(id)}/pdf?${q(fy)}`,
  list: (fy: string) => v1<AccountingReceiptList>(`/accounting/receipts?${q(fy)}`),
  get: (fy: string, id: string) => v1<AccountingReceipt>(`/accounting/receipts/${id}?${q(fy)}`),
  register: (body: AccountingReceiptCreate) =>
    v1<{ id: string }>('/accounting/receipts', 'POST', body),
  confirm: (fy: string, id: string) =>
    v1<{ receiptNo: number }>(`/accounting/receipts/${id}/confirm?${q(fy)}`, 'POST'),
  /** 登録した本人が、下書き・差し戻しの領収書を直す（提出したものはサーバーが止める） */
  update: (fy: string, id: string, body: AccountingReceiptCreate) =>
    v1<void>(`/accounting/receipts/${id}?${q(fy)}`, 'PUT', body),
  /** 登録した本人が、下書き・差し戻しのものを削除する（提出したものはサーバーが止める） */
  remove: (fy: string, id: string) => v1<void>(`/accounting/receipts/${id}?${q(fy)}`, 'DELETE'),
  /** PDF を読み取って候補を返す（保存はしない）。鍵がなければ 503 */
  read: (fy: string, id: string) =>
    v1<components['schemas']['AccountingReceiptReading']>(
      `/accounting/receipts/${id}/read?${q(fy)}`,
      'POST',
    ),
  /** 登録した本人が、下書きを提出して確認待ちにする（必要な項目と二重登録を、サーバーが確かめる） */
  submit: (fy: string, id: string) =>
    v1<AccountingReceipt>(`/accounting/receipts/${id}/submit?${q(fy)}`, 'POST'),
  /** 紙の原本を受け取ったかを残す（会計の担当・管理者） */
  setPaperReceived: (fy: string, id: string, received: boolean) =>
    v1<AccountingReceipt>(`/accounting/receipts/${id}/paper-received?${q(fy)}`, 'POST', {
      received,
    }),
  /** 会計の担当が、理由をつけて差し戻す */
  return: (fy: string, id: string, reason: string) =>
    v1<void>(`/accounting/receipts/${id}/return?${q(fy)}`, 'POST', { reason }),
};

export type AccountingStaffList = components['schemas']['AccountingStaffList'];
export type AccountingMe = components['schemas']['AccountingMe'];
export type AccountingTransferRequestList = components['schemas']['AccountingTransferRequestList'];
export type AccountingTransferRequestItem = components['schemas']['AccountingTransferRequestItem'];

/** 自分の会計の権限（今の年度）。取れなければ null（メニューに出ないだけ） */
export async function fetchAccountingAccess(
  fiscalYears: { id: string; isCurrent: boolean }[],
): Promise<AccountingMe | null> {
  const fy = fiscalYears.find((y) => y.isCurrent);
  if (!fy) return null;
  return accountingApi.me(fy.id).catch(() => null);
}

/** 円の表示（桁区切り） */
export const yen = (n: number) => n.toLocaleString('ja-JP');

/** 預り金の様式1〜3を、入れた値で埋めた Excel にする（POST。本文は JSON、答えは Excel）。権限はサーバーが確かめる */
export type YokarikinTransferInput = { date: string; count: number; amountYen: number };
export type YokarikinInvoiceInput = {
  date: string;
  title: string;
  billedYen: number;
  feeYen: number;
  payee: string;
  byTransfer: boolean;
};
export type CashFundFormInput = {
  mode: 'estimate' | 'settle';
  date?: string;
  title?: string;
  payeeName?: string;
  estimates?: { name: string; amountYen: number }[];
};

async function postXlsx(path: string, body: unknown): Promise<Blob> {
  const res = await fetch(`/api/v1${path}`, {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify(body),
  });
  if (!res.ok) throw new Error(`status ${res.status}`);
  return res.blob();
}

export const yokarikinApi = {
  transfer: (fy: string, body: YokarikinTransferInput) =>
    postXlsx(`/accounting/yokarikin-form/transfer?${q(fy)}`, body),
  invoice: (fy: string, body: YokarikinInvoiceInput) =>
    postXlsx(`/accounting/yokarikin-form/invoice?${q(fy)}`, body),
  cashFund: (fy: string, deptId: string, body: CashFundFormInput) =>
    postXlsx(`/accounting/cash-funds/${deptId}/form?${q(fy)}`, body),
};
