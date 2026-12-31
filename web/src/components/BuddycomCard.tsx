import { TEXTS } from '@/lib/texts';
import { Check, Copy, Eye, EyeOff } from 'lucide-react';
import { useState } from 'react';
import {
  toast,
  Button,
  Card,
  CardContent,
  CardDescription,
  CardHeader,
  CardTitle,
} from '@kosensai/ui';
import { markBuddycomViewed, type MyBuddycom } from '../api';
import { mdhm } from '@/lib/datetime';

const T = TEXTS.buddycomCard;

export async function copyText(text: string, label: string) {
  try {
    await navigator.clipboard.writeText(text);
    toast.success(T.copiedToast(label));
  } catch {
    toast.error(T.copyFailed);
  }
}

/** ログインIDやパスワードの1行。パスワードは伏せ字から始め、タップで表示する */
export function SecretRow({
  label,
  value,
  secret,
  onReveal,
}: {
  label: string;
  value: string;
  secret?: boolean;
  onReveal?: () => void;
}) {
  const [shown, setShown] = useState(false);
  return (
    <div className="space-y-1">
      <p className="text-muted-foreground text-xs">{label}</p>
      <div className="flex items-center gap-2">
        <p className="min-w-0 flex-1 font-mono text-base break-all">
          {secret && !shown ? '•'.repeat(Math.min(value.length, 12)) : value}
        </p>
        {secret && (
          <Button
            variant="outline"
            size="icon"
            className="size-11 shrink-0"
            aria-label={
              shown ? TEXTS.buddycomCard.hideValue(label) : TEXTS.buddycomCard.showValue(label)
            }
            aria-pressed={shown}
            onClick={() => {
              if (!shown) onReveal?.();
              setShown(!shown);
            }}
          >
            {shown ? <EyeOff aria-hidden /> : <Eye aria-hidden />}
          </Button>
        )}
        <Button
          variant="outline"
          size="icon"
          className="size-11 shrink-0"
          aria-label={T.copyLabel(label)}
          onClick={() => {
            if (secret && !shown) onReveal?.();
            void copyText(value, label);
          }}
        >
          <Copy aria-hidden />
        </Button>
      </div>
    </div>
  );
}

/** Buddycom のカード（ホーム・Buddycom の画面）。配布期間外・アカウントなしの人には出さない（data が null のとき呼び出し側が文を出す） */
export function BuddycomCard({ data }: { data: MyBuddycom }) {
  const [viewed, setViewed] = useState(!!data.viewedAt);
  // 初めて表示・コピーしたときだけ、受け取り確認として記録する
  const onReveal = () => {
    if (viewed) return;
    setViewed(true);
    void markBuddycomViewed();
  };
  return (
    <Card>
      <CardHeader>
        <CardTitle className="flex items-center justify-between text-base">
          Buddycom
          {viewed && (
            <Check className="text-muted-foreground size-4" aria-label={T.confirmedLabel} />
          )}
        </CardTitle>
        {data.closesAt && <CardDescription>{T.validUntil(mdhm(data.closesAt))}</CardDescription>}
      </CardHeader>
      <CardContent className="space-y-4">
        <SecretRow label={TEXTS.buddycomCard.loginId} value={data.loginId} />
        <SecretRow
          label={TEXTS.buddycomCard.initialPassword}
          value={data.password}
          secret
          onReveal={onReveal}
        />
      </CardContent>
    </Card>
  );
}
