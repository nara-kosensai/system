import type { ComponentType } from 'react';

// 画面ごとに別ファイルにして、必要になったときに読み込む（一般ユーザーに管理者画面を配信しない）
const modules = {
  AccountingBudget: () => import('./AccountingBudget'),
  AccountingBudgetSettings: () => import('./AccountingBudgetSettings'),
  AccountingStaff: () => import('./AccountingStaff'),
  AccountingReceipts: () => import('./AccountingReceipts'),
  AccountingAdvances: () => import('./AccountingAdvances'),
  AccountingCashFunds: () => import('./AccountingCashFunds'),
  AccountingSubmissions: () => import('./AccountingSubmissions'),
  AccountingClosing: () => import('./AccountingClosing'),
  AccountingSubmissionNew: () => import('./AccountingSubmissionNew'),
  AccountingSubmissionDetail: () => import('./AccountingSubmissionDetail'),
  AccountingMcp: () => import('./AccountingMcp'),
  AccountingReceiptNew: () => import('./AccountingReceiptNew'),
  AccountingReceiptDetail: () => import('./AccountingReceiptDetail'),
  AccountingReceiptEdit: () => import('./AccountingReceiptEdit'),
  AdminAi: () => import('./AdminAi'),
  AdminStagingAccess: () => import('./AdminStagingAccess'),
  AdminApprovals: () => import('./AdminApprovals'),
  AdminAudit: () => import('./AdminAudit'),
  AdminBuddycom: () => import('./AdminBuddycom'),
  AdminBuddycomPeriods: () => import('./AdminBuddycomPeriods'),
  AdminDashboard: () => import('./AdminDashboard'),
  AdminDepartments: () => import('./AdminDepartments'),
  AdminEditions: () => import('./AdminEditions'),
  AdminYearSetup: () => import('./AdminYearSetup'),
  AdminParticipations: () => import('./AdminParticipations'),
  AdminEditionDetail: () => import('./AdminEditionDetail'),
  AdminForms: () => import('./AdminForms'),
  AdminForm: () => import('./AdminForm'),
  AdminFormResults: () => import('./AdminFormResults'),
  AdminFormRoles: () => import('./AdminFormRoles'),
  AdminInvites: () => import('./AdminInvites'),
  AdminEventDay: () => import('./AdminEventDay'),
  AdminPrint: () => import('./AdminPrint'),
  ShiftBoard: () => import('./shiftboard/ShiftBoard'),
  ShiftPost: () => import('./shiftsetup/ShiftPost'),
  ShiftRequests: () => import('./ShiftRequests'),
  ShiftSetup: () => import('./shiftsetup/ShiftSetup'),
  AdminSettings: () => import('./AdminSettings'),
  AdminUserDetail: () => import('./AdminUserDetail'),
  AdminUnusedPeople: () => import('./AdminUnusedPeople'),
  AdminUsers: () => import('./AdminUsers'),
  Availability: () => import('./Availability'),
  Inbox: () => import('./Inbox'),
  McpAuthorize: () => import('./McpAuthorize'),
  Join: () => import('./Join'),
  EnterInviteCode: () => import('./Join'),
  JoinDone: () => import('./Join'),
  Catalog: () => import('./Catalog'),
  MapView: () => import('./MapView'),
  MyShifts: () => import('./MyShifts'),
  OrgChart: () => import('./OrgChart'),
  OrgCreate: () => import('./orgs/CreateOrg'),
  OrgSubmission: () => import('./orgs/Submission'),
  OrgSubmissions: () => import('./orgs/Submissions'),
  OrgList: () => import('./orgs/OrgList'),
  OrgMaterials: () => import('./orgs/Materials'),
  OrgMembers: () => import('./orgs/Members'),
  OrgOverview: () => import('./orgs/Overview'),
  ReviewQueue: () => import('./review/Queue'),
  ReviewExports: () => import('./review/Exports'),
  ReviewRequirement: () => import('./review/RequirementTable'),
  ReviewStatus: () => import('./review/Status'),
  ReviewSubmission: () => import('./review/Submission'),
  NotificationSettings: () => import('./NotificationSettings'),
  SettingsActivity: () => import('./SettingsActivity'),
  SettingsCopyright: () => import('./SettingsCopyright'),
  SettingsAccount: () => import('./SettingsAccount'),
  SettingsData: () => import('./SettingsData'),
  SettingsDisplay: () => import('./SettingsDisplay'),
  SettingsPush: () => import('./SettingsPush'),
  SettingsWithdraw: () => import('./SettingsWithdraw'),
  Settings: () => import('./Settings'),
  Shifts: () => import('./Shifts'),
  StaffAnnouncements: () => import('./StaffAnnouncements'),
  StaffMaterials: () => import('./StaffMaterials'),
  StaffBuddycom: () => import('./StaffBuddycom'),
} as const;
type Name = keyof typeof modules;
export const routeNames = Object.keys(modules) as Name[];

export const lazyRoute = (name: Name) => () =>
  modules[name]().then((m) => ({ Component: (m as Record<string, ComponentType>)[name]! }));

const MEMBER: Name[] = [
  'Availability',
  'Catalog',
  'Inbox',
  'MyShifts',
  'OrgChart',
  'Settings',
  'SettingsActivity',
  'SettingsAccount',
  'SettingsData',
  'SettingsDisplay',
  'SettingsPush',
  'Shifts',
  'StaffAnnouncements',
  'StaffBuddycom',
];
// マップは重い（MapLibre）ので、先読みしない。開いたときに読み込む

/** 画面が落ち着いたあとに、これから使いそうな画面を先に読み込んでおく（初めて開くときの待ちをなくす） */
export function prefetchRoutes(isAdmin: boolean) {
  const names = (Object.keys(modules) as Name[]).filter(
    (n) => n !== 'MapView' && (isAdmin || MEMBER.includes(n)),
  );
  const load = () => names.forEach((n) => void modules[n]().catch(() => undefined));
  if ('requestIdleCallback' in window) window.requestIdleCallback(load, { timeout: 4000 });
  else setTimeout(load, 2000);
}
