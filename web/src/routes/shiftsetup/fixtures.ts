import type { AdminUser, Department, Post, ScopesData, Slot } from '../../api';

/** 準備・希望の画面のテストで使うデータ。総務部（1）と模擬店部（2）、日程は 11/7・11/8 */
export const departments = [
  { id: 1, name: '総務部' },
  { id: 2, name: '模擬店部' },
] as Department[];
const post = (id: number, departmentId: number, name: string, over: Partial<Post> = {}): Post => ({
  id,
  departmentId,
  name,
  restricted: false,
  memberIds: [],
  sharedDepartmentIds: [],
  ...over,
});
export const posts = [
  post(10, 1, '受付'),
  post(12, 1, '本部', { restricted: true, memberIds: [100] }),
  post(11, 2, '調理', { restricted: true, memberIds: [101] }),
];
export const user = (id: number, name: string, departmentId: number) =>
  ({
    id,
    name,
    email: `u${id}@example.test`,
    targetMinutes: null,
    roles: [{ departmentId, requiresAvailability: true }],
  }) as unknown as AdminUser;
export const users = [user(100, '山田', 1), user(101, '佐藤', 2), user(102, '鈴木', 2)];
export const at = (day: string, time: string) => new Date(`${day}T${time}`).toISOString();
export const slot = (
  id: number,
  p: Post,
  day: string,
  from: string,
  to: string,
  people = 1,
): Slot => ({
  id,
  departmentId: p.departmentId,
  postId: p.id,
  startsAt: at(day, from),
  endsAt: at(day, to),
  minPeople: people,
  maxPeople: people + 1,
});
export const slots = [
  slot(1, posts[0]!, '2026-11-07', '09:00', '11:00', 2),
  slot(2, posts[0]!, '2026-11-07', '11:00', '13:00', 3),
  slot(3, posts[0]!, '2026-11-09', '09:00', '10:00'),
];
const global = { opensAt: at('2026-10-01', '09:00'), closesAt: at('2099-10-20', '18:00') };
const days = ['2026-11-07', '2026-11-08'];
const resolved = (id: number) =>
  ({ id, ...global, days, periodFrom: 'global', daysFrom: 'global' }) as const;
export const scopes: ScopesData = {
  eventDays: days,
  eventDaysSaved: true,
  global,
  scopes: [],
  departments: [resolved(1), resolved(2)],
  posts: posts.map((p) => ({ ...resolved(p.id), departmentId: p.departmentId })),
};
export const setupData = {
  departments,
  posts,
  slots,
  users,
  scopes,
  excludedSlotIds: [3],
  meId: 100,
};
