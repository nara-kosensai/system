import { v1 } from '@/lib/auth';
import { TEXTS } from './texts';

const T = TEXTS.rosterImport;

/** 名簿の CSV の取り込み（代表者・管理者。10-FR-60・61） */

export type RosterAction = 'add' | 'unchanged' | 'conflict' | 'rule-violation' | 'unknown-person';

export type RosterRow = {
  line: number;
  email: string;
  participation: string;
  role: string;
  action: RosterAction;
  reason: string;
};

export type RosterJob = {
  jobId: string;
  status: 'queued' | 'running' | 'applied' | 'blocked' | 'failed';
  error: string;
  rows?: RosterRow[];
};

const enc = encodeURIComponent;
const yearPath = (orgId: string, yearId: string) =>
  `/organizations/${enc(orgId)}/fiscal-years/${enc(yearId)}`;

export const rosterImportApi = {
  /** 書き込まずに、一行ごとの結果を返す */
  preview: (orgId: string, yearId: string, csvBase64: string) =>
    v1<{ rows: RosterRow[] }>(`${yearPath(orgId, yearId)}/roster-import/preview`, 'POST', {
      csvBase64,
    }),
  /** 取り込みを待ち行列に入れる（ワーカーが書く） */
  enqueue: (orgId: string, yearId: string, csvBase64: string) =>
    v1<{ jobId: string }>(`${yearPath(orgId, yearId)}/roster-import-jobs`, 'POST', { csvBase64 }),
  job: (jobId: string) => v1<RosterJob>(`/roster-import-jobs/${enc(jobId)}`),
};

/** 選んだファイルの中身を、そのままの bytes で base64 にする（文字コードは見ない。サーバーが読む） */
export function fileToBase64(file: File): Promise<string> {
  return new Promise((resolve, reject) => {
    const reader = new FileReader();
    reader.onload = () => {
      const bytes = new Uint8Array(reader.result as ArrayBuffer);
      let bin = '';
      for (let i = 0; i < bytes.length; i += 0x8000) {
        bin += String.fromCharCode(...bytes.subarray(i, i + 0x8000));
      }
      resolve(btoa(bin));
    };
    reader.onerror = () => reject(reader.error ?? new Error(T.fileFetchFailed));
    reader.readAsArrayBuffer(file);
  });
}

export const rosterActionLabel = (a: RosterAction): string =>
  ({
    add: TEXTS.common.add,
    unchanged: T.rosterActionLabelUnchanged,
    conflict: T.rosterActionLabelConflict,
    'rule-violation': T.rosterActionLabelRuleViolation,
    'unknown-person': T.rosterActionLabelUnknownPerson,
  })[a];

/** 取り込めない行（衝突・決まり違反）があると、サーバーは何も書かない */
export const rosterBlocked = (rows: RosterRow[]): boolean =>
  rows.some((r) => r.action === 'conflict' || r.action === 'rule-violation');
