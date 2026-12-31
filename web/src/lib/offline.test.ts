// @vitest-environment jsdom
import { beforeEach, describe, expect, it } from 'vitest';
import { adoptOwner, clearSnapshots, withSnapshot } from './offline';

const ok =
  <T>(v: T) =>
  () =>
    Promise.resolve(v);
const fail = (e: Error) => () => Promise.reject(e);

describe('withSnapshot', () => {
  beforeEach(() => clearSnapshots());

  it('成功した結果を控え、通信失敗のときに控えを返す', async () => {
    await withSnapshot('k', ok({ a: 1 }));
    const r = await withSnapshot('k', fail(new TypeError('Failed to fetch')));
    expect(r).toEqual({ a: 1 });
  });

  it('控えがなければ元のエラーを投げる', async () => {
    await expect(withSnapshot('none', fail(new TypeError('x')))).rejects.toThrow('x');
  });

  it('サーバーのエラーは控えで隠さない', async () => {
    await withSnapshot('k', ok(1));
    await expect(withSnapshot('k', fail(new Error('403')))).rejects.toThrow('403');
  });

  it('null は控えず、ログアウトで控えを消す', async () => {
    await withSnapshot('n', ok(null));
    await expect(withSnapshot('n', fail(new TypeError('x')))).rejects.toThrow();
    await withSnapshot('k', ok(1));
    clearSnapshots();
    await expect(withSnapshot('k', fail(new TypeError('x')))).rejects.toThrow();
  });
});

describe('adoptOwner', () => {
  beforeEach(() => clearSnapshots());

  it('別の利用者になったら、前の控えと下書きを消す', async () => {
    adoptOwner(1);
    await withSnapshot('shifts', ok([1]));
    localStorage.setItem('availability-draft:me', '[]');
    adoptOwner(1);
    expect(localStorage.getItem('availability-draft:me')).not.toBeNull();
    adoptOwner(2);
    expect(localStorage.getItem('availability-draft:me')).toBeNull();
    await expect(withSnapshot('shifts', fail(new TypeError('x')))).rejects.toThrow();
  });

  it('401（null）で控えと下書きを消す', async () => {
    adoptOwner(1);
    await withSnapshot('shifts', ok([1]));
    localStorage.setItem('availability-draft:5', '[]');
    adoptOwner(null);
    expect(localStorage.getItem('availability-draft:5')).toBeNull();
    await expect(withSnapshot('shifts', fail(new TypeError('x')))).rejects.toThrow();
  });
});
