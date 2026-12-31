import { describe, expect, it } from 'vitest';
import { isRosterOnly } from './groups';

describe('執行部・放送部だけの人（10-FR-58）', () => {
  it('執行部・放送部の所属だけの人は、ホーム・受信箱・設定と Buddycom のカードだけ', () => {
    expect(isRosterOnly({ isAdmin: false, groups: ['executive'], hasOtherWork: false })).toBe(true);
    expect(
      isRosterOnly({ isAdmin: false, groups: ['executive', 'broadcast'], hasOtherWork: false }),
    ).toBe(true);
  });

  it('高実の所属（兼務）・ほかの所属（団体・審査）・管理者は、ふつうの画面', () => {
    expect(
      isRosterOnly({ isAdmin: false, groups: ['executive', 'committee'], hasOtherWork: false }),
    ).toBe(false);
    expect(isRosterOnly({ isAdmin: false, groups: ['executive'], hasOtherWork: true })).toBe(false);
    expect(isRosterOnly({ isAdmin: true, groups: ['executive'], hasOtherWork: false })).toBe(false);
  });

  it('所属がない人は、ふつうの画面（名簿だけの人ではない）', () => {
    expect(isRosterOnly({ isAdmin: false, groups: [], hasOtherWork: false })).toBe(false);
  });
});
