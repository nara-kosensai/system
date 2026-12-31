import { MoreHorizontal, Printer, SlidersHorizontal } from 'lucide-react';
import { useNavigate } from 'react-router';
import {
  Button,
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuTrigger,
  Tabs,
  TabsList,
  TabsTrigger,
} from '@kosensai/ui';
import type { InputStatus } from '@/api';
import { TEXTS } from '@/lib/texts';

const T = TEXTS.shiftNav;

/** 希望を出した人数と、希望が必要な人数（希望のタブに出す。希望が必要な人だけ数える） */
export const requestCount = (status: InputStatus[]) => {
  const required = status.filter((s) => s.required);
  return { submitted: required.filter((s) => s.submittedAt).length, required: required.length };
};

/** シフトの入口の 2 つの画面（シフト表・希望）を切り替える。メニューの「シフト」1つにまとめた */
export function ShiftTabs({
  current,
  requests,
}: {
  current: 'board' | 'requests';
  /** 希望のタブの「25/39」。出さないときは省く */
  requests?: { submitted: number; required: number };
}) {
  const navigate = useNavigate();
  return (
    <Tabs
      value={current}
      onValueChange={(v) =>
        void navigate(v === 'requests' ? '/admin/shifts/requests' : '/admin/shifts')
      }
    >
      <TabsList aria-label={T.tabsLabel}>
        <TabsTrigger value="board">{T.board}</TabsTrigger>
        <TabsTrigger value="requests">
          {requests
            ? `${T.requests} ${T.requestsCount(requests.submitted, requests.required)}`
            : T.requests}
        </TabsTrigger>
      </TabsList>
    </Tabs>
  );
}

/** 年に数回しか使わない作業（印刷・出力、準備）を入れる「…」。準備は画面の「…」の中に置く */
export function ShiftMoreMenu() {
  const navigate = useNavigate();
  return (
    <DropdownMenu>
      <DropdownMenuTrigger render={<Button variant="outline" size="icon" aria-label={T.more} />}>
        <MoreHorizontal aria-hidden />
      </DropdownMenuTrigger>
      <DropdownMenuContent align="end">
        <DropdownMenuItem onClick={() => void navigate('/admin/exports')}>
          <Printer aria-hidden />
          {T.print}
        </DropdownMenuItem>
        <DropdownMenuItem onClick={() => void navigate('/admin/shifts/setup')}>
          <SlidersHorizontal aria-hidden />
          {T.setup}
        </DropdownMenuItem>
      </DropdownMenuContent>
    </DropdownMenu>
  );
}
