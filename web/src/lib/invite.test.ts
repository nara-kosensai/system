import { describe, expect, it } from 'vitest';
import {
  EMPTY_INVITE_FORM,
  expiresAtFromDays,
  joinErrorText,
  joinNotice,
  normalizeCode,
  toCreateBody,
} from './invite';
import { TEXTS } from './texts';

const now = new Date('2026-12-22T10:00:00.000Z');

describe('招待コードの作成の要求', () => {
  it('既定は所属だけ・期限14日・上限なし（参加と役割は付けない）', () => {
    const body = toCreateBody(EMPTY_INVITE_FORM, now);
    expect(body).toEqual({
      affiliation: 'student',
      expiresAt: '2027-01-05T10:00:00.000Z',
    });
    expect(body).not.toHaveProperty('participationId');
    expect(body).not.toHaveProperty('role');
    expect(body).not.toHaveProperty('maxUses');
    expect(body).not.toHaveProperty('label');
  });

  it('参加を選んだときだけ、役割を付ける（役割が空なら構成員）', () => {
    const body = toCreateBody(
      { ...EMPTY_INVITE_FORM, participationId: 'p-1', role: '', label: '  店  ' },
      now,
    );
    expect(body.participationId).toBe('p-1');
    expect(body.role).toBe('member');
    expect(body.label).toBe('店');
  });

  it('役割は、参加がなければ送らない（参加だけの役割は作らない）', () => {
    const body = toCreateBody({ ...EMPTY_INVITE_FORM, role: 'performer' }, now);
    expect(body).not.toHaveProperty('role');
  });

  it('Buddycom の利用者にするコードは、所属と役職を付ける（参加があれば付けない）', () => {
    const form = {
      ...EMPTY_INVITE_FORM,
      licenseGroup: 'executive' as const,
      licenseTitle: ' 書記 ',
    };
    expect(toCreateBody(form, now)).toMatchObject({
      licenseGroup: 'executive',
      licenseTitle: '書記',
    });
    expect(toCreateBody({ ...form, participationId: 'p-1' }, now)).not.toHaveProperty(
      'licenseGroup',
    );
  });

  it('上限は、数字があるときだけ送る', () => {
    expect(toCreateBody({ ...EMPTY_INVITE_FORM, maxUses: ' 25 ' }, now).maxUses).toBe(25);
    expect(toCreateBody({ ...EMPTY_INVITE_FORM, maxUses: '  ' }, now)).not.toHaveProperty(
      'maxUses',
    );
  });
});

describe('期限', () => {
  it('今から日数ぶん先の時刻を返す', () => {
    expect(expiresAtFromDays(90, now)).toBe('2027-03-22T10:00:00.000Z');
  });
});

describe('コードの入力', () => {
  it('小文字・全角・空白・ハイフンをそろえる', () => {
    for (const v of ['AB2CD3EF', ' ab2c-d3ef ', 'ＡＢ２Ｃ　Ｄ３ＥＦ', 'ab2cーd3ef'])
      expect(normalizeCode(v)).toBe('AB2CD3EF');
  });
});

describe('使えないコードの文言', () => {
  it('理由ごとに、次にすることを案内する', () => {
    expect(joinErrorText('invite-link-unusable')).toBe(TEXTS.join.unusable);
    expect(joinErrorText('rate-limited')).toBe(TEXTS.join.rateLimited);
    expect(joinErrorText('')).toBe(TEXTS.join.checkFailed);
  });
  it('戻ってきた理由と、以前の招待URL を案内する', () => {
    expect(joinNotice('unusable')).toBe(TEXTS.join.unusable);
    expect(joinNotice('url')).toBe(TEXTS.join.urlRetired);
    expect(joinNotice(null)).toBeNull();
  });
});
