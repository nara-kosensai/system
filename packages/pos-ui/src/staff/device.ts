import { createContext, useContext } from 'react';
import type { DeviceSelf } from '../api/client';

/** 共用端末（Cookie の登録）なら、その端末。ログインした担当・店長なら null */
export const DeviceContext = createContext<DeviceSelf | null>(null);

export const useDevice = () => useContext(DeviceContext);

/** 端末の用途ごとの最初の画面（21-FR-03） */
export function purposeHome(device: Pick<DeviceSelf, 'purpose' | 'shop'>): string {
  const base = `/shops/${device.shop.id}`;
  switch (device.purpose) {
    case 'kitchen':
      return `${base}/kitchen`;
    case 'display':
      return `${base}/display`;
    case 'signage':
      return `${base}/signage`;
    default:
      return base;
  }
}

/** 端末の用途で使ってよい画面（レジ: 注文・品切れ。キッチン: 一覧・状態。表示: 番号だけ。API の x-pos-device と同じ） */
export function allowedSubpath(purpose: DeviceSelf['purpose']): string {
  switch (purpose) {
    case 'kitchen':
      return '/kitchen';
    case 'display':
      return '/display';
    case 'signage':
      return '/signage';
    default:
      return '';
  }
}
