/** ステージング環境に入れる人（SPEC-26）の API。変更は、サーバーが Cloudflare Access に反映する */
import type { components } from '@/lib/api/schema';
import { ProblemError, v1 } from '@/lib/auth';
import { TEXTS } from '@/lib/texts';

export type StagingAccess = components['schemas']['StagingAccess'];
export type StagingAccessGroup = components['schemas']['StagingAccessGroup'];

const enc = encodeURIComponent;
const member = (group: string, person: string) =>
  `/staging-access/${enc(group)}/members/${enc(person)}`;
const guestPath = (group: string) => `/staging-access/${enc(group)}/guests`;

export const stagingAccessApi = {
  list: () => v1<StagingAccess>('/staging-access'),
  /** KOS に登録のない人を追加する。同じメールの人が KOS にいれば、画面で探して追加するよう返す */
  addGuest: async (group: string, body: { name: string; email: string }) => {
    try {
      return await v1<StagingAccessGroup>(guestPath(group), 'POST', body);
    } catch (e) {
      if (e instanceof ProblemError && e.problem === 'person-exists')
        throw new Error(TEXTS.stagingAccess.guestPersonExists, { cause: e });
      if (e instanceof ProblemError && e.problem === 'group-full')
        throw new Error(TEXTS.stagingAccess.full, { cause: e });
      if (e instanceof ProblemError && e.status === 422)
        throw new Error(TEXTS.stagingAccess.guestInvalid, { cause: e });
      throw e;
    }
  },
  removeGuest: (group: string, guest: string) =>
    v1<StagingAccessGroup>(`${guestPath(group)}/${enc(guest)}`, 'DELETE'),
  add: async (group: string, person: string) => {
    try {
      return await v1<StagingAccessGroup>(member(group, person), 'PUT');
    } catch (e) {
      if (e instanceof ProblemError && e.problem === 'person-inactive')
        throw new Error(TEXTS.stagingAccess.personInactive, { cause: e });
      if (e instanceof ProblemError && e.problem === 'group-full')
        throw new Error(TEXTS.stagingAccess.full, { cause: e });
      throw e;
    }
  },
  remove: (group: string, person: string) =>
    v1<StagingAccessGroup>(member(group, person), 'DELETE'),
  sync: (group: string) => v1<StagingAccessGroup>(`/staging-access/${enc(group)}/sync`, 'POST'),
};
