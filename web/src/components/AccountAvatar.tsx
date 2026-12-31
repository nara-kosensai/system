import { Avatar, AvatarFallback, AvatarImage, cn } from '@kosensai/ui';
import { CircleUserRound } from 'lucide-react';
import { useEffect, useState } from 'react';
import { fetchAccountPhotoUrl, onAccountPhotoChange } from '@/lib/accountPhoto';

/**
 * 自分のアイコン。Microsoft アカウントの写真があれば写真、なければ既定の絵（CircleUserRound）。
 * 名前はそばに出すので、画像の代替文字は空にする。写真の URL は /api/v1/me から一度だけ取り、写真を消したら取り直す。
 */
export function AccountAvatar({ className }: { className?: string }) {
  const [src, setSrc] = useState<string | null>(null);
  useEffect(() => {
    let alive = true;
    const load = () =>
      void fetchAccountPhotoUrl().then((u) => {
        if (alive) setSrc(u);
      });
    load();
    const off = onAccountPhotoChange(load);
    return () => {
      alive = false;
      off();
    };
  }, []);
  return (
    <Avatar className={cn('size-6 bg-transparent text-current', className)}>
      {src && <AvatarImage src={src} alt="" />}
      <AvatarFallback className="bg-transparent text-current">
        <CircleUserRound className="size-[70%]" aria-hidden />
      </AvatarFallback>
    </Avatar>
  );
}
