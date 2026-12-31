import type { AvailabilityData, MyBuddycom } from '../api';
import { inboxLink, type InboxItem, type InboxLink } from './inbox';
import { workspaceOf } from './workspaces';
import { TEXTS } from './texts';

const T = TEXTS.todos;

/** ホームの「やること」の1件。どの機能の分も同じ形で並べる（SPEC-20 §4-2） */
export type Todo = {
  key: string;
  title: string;
  detail?: string;
  /** 行き先のワークスペース名 */
  workspace?: string;
  link: InboxLink | null;
  dueAt?: string;
  /** 受信箱の項目。開いたら既読にする */
  inboxId?: string;
};

const workspaceName = (link: InboxLink | null) => {
  if (link?.kind !== 'app') return undefined;
  const path = link.href.split(/[?#]/)[0]!;
  return path.startsWith('/orgs/') ? TEXTS.common.backOrgs : workspaceOf(path)?.label;
};

/** 期限の近い順。期限のないものは後ろ */
export function buildTodos({
  availability: a,
  buddycom,
  inbox,
}: {
  /** 旧の API（スタッフの希望）を使えない人は null */
  availability: AvailabilityData | null;
  buddycom: MyBuddycom | null;
  inbox: InboxItem[];
}): Todo[] {
  const todos: Todo[] = inbox
    .filter((i) => i.kind === 'todo' && !i.done)
    .map((i) => {
      const link = inboxLink(i.link);
      return {
        key: i.id,
        inboxId: i.id,
        title: i.title,
        detail: i.body || undefined,
        link,
        workspace: workspaceName(link),
        dueAt: i.dueAt,
      };
    });
  if (a && a.departments.length > 0 && a.open && !a.submittedAt) {
    // 締切は部門ごとに違うことがあるので、受付中の部門のうち最も早い締切を出す
    const closesAt = a.departments
      .filter((d) => d.open && d.closesAt)
      .map((d) => d.closesAt!)
      .sort()[0];
    todos.push({
      key: 'availability',
      title: T.shiftPreferenceTodo,
      link: { href: '/staff/shifts/requests', kind: 'app' },
      workspace: T.staffWorkspaceLabel,
      dueAt: closesAt,
    });
  }
  if (buddycom && !buddycom.viewedAt)
    todos.push({
      key: 'buddycom',
      title: T.buddycomLoginCheckTodo,
      link: { href: '/staff/buddycom', kind: 'app' },
      workspace: T.staffWorkspaceLabel,
      dueAt: buddycom.closesAt ?? undefined,
    });
  const at = (t: Todo) => (t.dueAt ? new Date(t.dueAt).getTime() : Infinity);
  return todos.sort((x, y) => (at(x) === at(y) ? 0 : at(x) - at(y)));
}
