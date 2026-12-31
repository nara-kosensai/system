import { TEXTS } from './texts';

const T = TEXTS.thirdPartyLicenses;
// 使用しているライブラリのライセンス情報（scripts/gen-licenses.mjs が作る web/public/licenses.json）

/** 1つのライブラリ。text は texts の添字（LICENSE と NOTICE など、複数ありうる） */
export type ThirdPartyPackage = {
  name: string;
  version: string;
  license: string;
  /** 画面（npm）・サーバー（go。Go の本体だけを載せる） */
  ecosystem: 'npm' | 'go';
  /** 配布元（https のときだけ） */
  url?: string;
  text: number[];
};

export type ThirdPartyLicenses = {
  packages: ThirdPartyPackage[];
  /** ライセンスの全文。同じ全文は1つにまとめてある */
  texts: string[];
};

/** /licenses.json を読む。取れなければ Error を投げる（画面のエラーの表示に任せる） */
export async function fetchThirdPartyLicenses(): Promise<ThirdPartyLicenses> {
  const res = await fetch('/licenses.json');
  if (!res.ok) throw new Error(T.licensesLoadFailed(res.status));
  return (await res.json()) as ThirdPartyLicenses;
}
