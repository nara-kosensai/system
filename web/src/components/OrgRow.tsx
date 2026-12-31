import { ChevronRight } from 'lucide-react';
import { Link } from 'react-router';
import { Badge } from '@kosensai/ui';
import { kindLabel, myRoleText, statusLabel, type MyParticipation } from '@/lib/orgs';
import { TEXTS } from '@/lib/texts';

const T = TEXTS.orgRow;

/** 団体（参加）の一覧の1行。行全体が概要への入口（スマホでも44px以上の高さ） */
export function OrgRow({ p }: { p: MyParticipation }) {
  const role = myRoleText(p);
  return (
    <li>
      <Link
        to={`/orgs/${p.id}`}
        className="hover:bg-accent/60 flex min-h-14 items-center gap-3 px-3 py-2"
      >
        <span className="min-w-0 flex-1">
          <span className="block truncate text-sm font-medium">{p.name}</span>
          <span className="text-muted-foreground block truncate text-xs">
            {[p.organizationName, p.fiscalYearName, kindLabel(p.kind), role]
              .filter(Boolean)
              .join(T.orgSeparator)}
          </span>
        </span>
        <Badge variant="outline" className="shrink-0">
          {statusLabel(p.status)}
        </Badge>
        <ChevronRight className="text-muted-foreground size-4 shrink-0" aria-hidden />
      </Link>
    </li>
  );
}
