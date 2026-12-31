import { MapPin } from 'lucide-react';
import { Link } from 'react-router';

/** 持ち場名。マップに印がある持ち場は、その印の位置を開くリンクにする（印がなければ、ただの文字） */
export function PostLink({
  postId,
  name,
  markedPosts,
}: {
  postId: number;
  name: string;
  /** マップに印がある持ち場の id */
  markedPosts: number[];
}) {
  if (!markedPosts.includes(postId)) return <>{name}</>;
  return (
    <Link
      to={`/staff/map?post=${postId}`}
      className="text-primary inline-flex min-h-8 items-center gap-0.5 underline-offset-2 hover:underline"
    >
      <MapPin className="size-3.5 shrink-0" aria-hidden />
      {name}
    </Link>
  );
}
