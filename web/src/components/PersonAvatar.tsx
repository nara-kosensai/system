import { Avatar, AvatarFallback, AvatarImage, cn } from '@kosensai/ui';
import { useEffect, useState } from 'react';
import { fetchPersonPhotoUrl } from '@/lib/personPhotos';

/**
 * 人のアイコン。Microsoft アカウントの写真があれば写真、なければ名前の頭文字。
 * 名前はいつもそばに出すので、読み上げからは外す。personId がない人（記録だけ残っている人など）は頭文字にする。
 */
export function PersonAvatar({
  personId,
  name,
  className,
}: {
  personId?: string | null;
  name: string;
  className?: string;
}) {
  const [photo, setPhoto] = useState<{ id: string; url: string | null } | null>(null);
  useEffect(() => {
    if (!personId) return;
    let alive = true;
    void fetchPersonPhotoUrl(personId).then((url) => {
      if (alive) setPhoto({ id: personId, url });
    });
    return () => {
      alive = false;
    };
  }, [personId]);
  // 行が別の人に変わった直後に、前の人の写真を出さない
  const src = photo && photo.id === personId ? photo.url : null;
  return (
    <Avatar aria-hidden className={cn('size-7', className)}>
      {src && <AvatarImage src={src} alt="" />}
      <AvatarFallback className="text-muted-foreground text-xs">{[...name][0]}</AvatarFallback>
    </Avatar>
  );
}
