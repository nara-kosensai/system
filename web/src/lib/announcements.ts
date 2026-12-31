/**
 * お知らせの一斉配信（SPEC-12 12-FR-30・31・32・33）の API と、画面の純粋な計算。
 * 送る前に件数を確かめる（dryRun）。全体は管理者だけ。ほかはその年度のスタッフが送れる。
 */
import type { components } from '@/lib/api/schema';
import { v1 } from '@/lib/auth';
import { jstInputToIso } from '@/lib/datetime';
import { inboxLink } from './inbox';
import { normalizeUrl } from './markdownLink';
import { TEXTS } from '@/lib/texts';
import { toConditions, type ConditionPicks } from '@/lib/targetConditions';
import type { NoticeAttachment } from '@/lib/inbox';
import { MAX_FILE_BYTES, type AttachedFile } from '@/lib/submissions';

const T = TEXTS.announcements;

export type AnnouncementTargetOptions = components['schemas']['AnnouncementTargetOptions'];
export type TargetField = components['schemas']['TargetField'];
export type TargetParticipation = components['schemas']['TargetParticipation'];
export type TargetCondition = components['schemas']['TargetCondition'];
export type AnnouncementTarget = components['schemas']['AnnouncementTarget'];
export type AnnouncementSummary = components['schemas']['AnnouncementSummary'];
export type AnnouncementRecipients = components['schemas']['AnnouncementRecipients'];
export type AnnouncementRequest = components['schemas']['AnnouncementRequest'];
export type AnnouncementResult = components['schemas']['AnnouncementResult'];

/** 送る相手の選び方。kind は参加の種類（展示・模擬店・企画）、picked は団体を選ぶ */
export type AnnounceChoice = 'all_staff' | 'exhibit' | 'shop' | 'stage' | 'picked';
export type AnnounceKind = 'exhibit' | 'shop' | 'stage';

/** 対象の選びの並び。「全体」は管理者だけ */
export const ANNOUNCE_CHOICES: { value: AnnounceChoice; label: string; adminOnly?: boolean }[] = [
  { value: 'all_staff', label: T.announceChoicesAllStaff, adminOnly: true },
  { value: 'exhibit', label: T.announceChoicesExhibit },
  { value: 'shop', label: T.announceChoicesShop },
  { value: 'stage', label: T.announceChoicesStage },
  { value: 'picked', label: T.announceChoicesPicked },
];

/** 本文の字数の上限（Markdown。API と同じ。12-FR-35） */
export const NOTICE_BODY_MAX = 5000;
/** 添付の件数の上限（12-FR-36）と、1件の大きさの上限（11-FR-51 と同じ 20MB） */
export const NOTICE_MAX_FILES = 10;
export const NOTICE_MAX_BYTES = MAX_FILE_BYTES;
/** 添付に選べる種類（11-FR-51）。画面の選ぶ窓と、送る前の確かめに使う */
export const NOTICE_FILE_ACCEPT = '.pdf,.docx,.xlsx,.png,.jpg,.jpeg,.webp,.heic';
const NOTICE_FILE_EXT = /\.(pdf|docx|xlsx|png|jpe?g|webp|heic)$/i;
export const isNoticeFileName = (name: string): boolean => NOTICE_FILE_EXT.test(name);

/** 検査を通った添付を、お知らせの添付の形にする（clean になったものは種類が入っている） */
export function noticeAttachmentOf(f: AttachedFile): NoticeAttachment {
  return { id: f.id, name: f.name, kind: f.kind as NoticeAttachment['kind'], size: f.size };
}

/** 一度に選べる団体の上限（API と同じ） */
export const ANNOUNCE_MAX_PARTICIPATIONS = 500;
/** 予約できる先の上限（API と同じ。1年以内） */
const SCHEDULE_MAX_MS = 365 * 24 * 60 * 60_000;

export type AnnounceForm = {
  choice: AnnounceChoice | null;
  title: string;
  body: string;
  link: string;
  /** 条件（参加の種類を選んだとき）。追加項目の key → 選んだ値。項目どうしは「かつ」、項目の中は「または」 */
  conditions: ConditionPicks;
  /** 添付（検査を通ったもの。送るときは id を fileIds で送る） */
  files: NoticeAttachment[];
  /** 団体を選ぶとき、選んだ参加の id */
  participationIds: string[];
  /** 団体を選ぶとき、代表者だけか全構成員か */
  pickedMembers: 'representatives' | 'members';
  /** 今すぐ送るか、日時を指定して予約するか */
  when: 'now' | 'at';
  /** 予約の日時（datetime-local・日本時間） */
  at: string;
};

export const EMPTY_ANNOUNCE_FORM: AnnounceForm = {
  choice: null,
  title: '',
  body: '',
  link: '',
  conditions: {},
  files: [],
  participationIds: [],
  pickedMembers: 'representatives',
  when: 'now',
  at: '',
};

/** 参加の種類を選んだときの条件の項目（その種類のもの） */
export function fieldsFor(fields: TargetField[], choice: AnnounceChoice | null): TargetField[] {
  if (choice === null || choice === 'all_staff' || choice === 'picked') return [];
  return fields.filter((f) => f.kind === choice);
}

/** 画面の条件を API の条件に変える（選んだ値のない項目は送らない） */
export function conditionsFor(
  fields: TargetField[],
  choice: AnnounceChoice | null,
  picked: ConditionPicks,
): TargetCondition[] {
  return toConditions(fieldsFor(fields, choice), picked);
}

/** 画面で選んだ対象を、API の対象に変える */
export function targetsFor(f: AnnounceForm, fields: TargetField[]): AnnouncementTarget[] {
  if (f.choice === null) return [];
  if (f.choice === 'all_staff') return [{ kind: 'all_staff' }];
  if (f.choice === 'picked') {
    return [
      {
        kind:
          f.pickedMembers === 'members' ? 'participation_members' : 'participation_representatives',
        participationIds: [...f.participationIds],
      },
    ];
  }
  const conditions = conditionsFor(fields, f.choice, f.conditions);
  return [
    {
      kind: 'participation_kind',
      participationKind: f.choice,
      ...(conditions.length > 0 ? { conditions } : {}),
    },
  ];
}

/** 「お知らせから開くページ」。貼り付けた KOS の URL は、/ からのパスにする。読めないものは元のまま返す */
export const announceLink = (raw: string): string => normalizeUrl(raw) ?? raw.trim();

/**
 * 送る前の内容の確かめ。問題があれば、その場所に出す日本語の一文を返す。
 * now は今の時刻（予約の日時の確かめに使う。試験で決めるため外から渡す）。
 */
export function announceProblem(f: AnnounceForm, now: number = Date.now()): string | null {
  const P = TEXTS.staffAnnouncements.problem;
  if (!f.choice) return P.chooseAudience;
  if (f.title.trim() === '') return P.enterTitle;
  if (Array.from(f.body).length > NOTICE_BODY_MAX) return P.bodyTooLong;
  const link = announceLink(f.link);
  if (link !== '' && !link.startsWith('/')) return P.linkOutside;
  if (link !== '' && inboxLink(link) === null) return P.linkUnknown;
  if (f.choice === 'picked') {
    if (f.participationIds.length === 0) return P.chooseOrg;
    if (f.participationIds.length > ANNOUNCE_MAX_PARTICIPATIONS)
      return P.tooManyOrgs(ANNOUNCE_MAX_PARTICIPATIONS);
  }
  if (f.when === 'at') {
    const iso = jstInputToIso(f.at);
    if (!iso) return P.enterSchedule;
    const t = Date.parse(iso);
    if (t <= now) return P.past;
    if (t > now + SCHEDULE_MAX_MS) return P.tooFar;
  }
  return null;
}

/** 予約の日時（ISO）。今すぐ送るときは undefined */
export function scheduledIso(f: AnnounceForm): string | undefined {
  return f.when === 'at' ? jstInputToIso(f.at) : undefined;
}

/** API の本文のうち、年度と dryRun を除いたもの（件数を確かめた内容の印にも使う） */
function requestBody(
  f: AnnounceForm,
  fields: TargetField[],
): Omit<AnnouncementRequest, 'fiscalYearId' | 'dryRun'> {
  const body = f.body.trim();
  const link = announceLink(f.link);
  const scheduledAt = scheduledIso(f);
  const fileIds = f.files.map((a) => a.id);
  return {
    title: f.title.trim(),
    ...(body !== '' ? { body } : {}),
    ...(link !== '' ? { link } : {}),
    ...(fileIds.length > 0 ? { fileIds } : {}),
    targets: targetsFor(f, fields),
    ...(scheduledAt !== undefined ? { scheduledAt } : {}),
  };
}

/**
 * 件数を確かめた内容の印。宛先・条件・日時・文の全部を含むので、どれかを変えたら、確かめ直すまで送れない。
 * 確かめた後に変えたら、件数は前のもののなので、印が変わる。
 */
export function announceKey(f: AnnounceForm, fields: TargetField[]): string {
  return JSON.stringify(requestBody(f, fields));
}

/** API の本文を作る（空の本文・リンク・添付は送らない。予約のときだけ scheduledAt を送る） */
export function announceRequest(
  f: AnnounceForm,
  fiscalYearId: string,
  fields: TargetField[],
  dryRun: boolean,
): AnnouncementRequest {
  return { fiscalYearId, ...requestBody(f, fields), dryRun };
}

export const announcementApi = {
  history: (fiscalYearId: string) =>
    v1<{ items: AnnouncementSummary[] }>(
      `/announcements?fiscalYearId=${encodeURIComponent(fiscalYearId)}`,
    ),
  targetOptions: (fiscalYearId: string) =>
    v1<AnnouncementTargetOptions>(
      `/announcements/target-options?fiscalYearId=${encodeURIComponent(fiscalYearId)}`,
    ),
  send: (body: AnnouncementRequest) => v1<AnnouncementResult>('/announcements', 'POST', body),
  cancel: (id: string) => v1<void>(`/announcements/${encodeURIComponent(id)}/cancel`, 'POST'),
  recipients: (id: string) =>
    v1<AnnouncementRecipients>(`/announcements/${encodeURIComponent(id)}/recipients`),
};
