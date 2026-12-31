import { useLoaderData, useNavigate, useParams } from 'react-router';
import type { AvailabilityData, MyShifts as MyShiftsData } from '../api';
import { EmbeddedPage, Page, PageHeader } from '@/components/Page';
import { Tabs, TabsContent, TabsList, TabsTrigger } from '@kosensai/ui';
import { Availability } from './Availability';
import { MyShifts } from './MyShifts';
import { TEXTS } from '@/lib/texts';

const T = TEXTS.shifts;

export type ShiftsData = {
  availability: AvailabilityData;
  shifts: MyShiftsData;
  /** マップに印がある持ち場の id */
  markedPosts: number[];
};

/**
 * 自分のシフトの入口。「シフト」（/staff/shifts/mine）と「希望」（/staff/shifts/requests）を、
 * 画面の中の2つのタブで切り替える。/staff/shifts は、いま必要なほうを開く
 */
export function Shifts() {
  const { availability, shifts, markedPosts } = useLoaderData<ShiftsData>();
  const { tab } = useParams();
  const navigate = useNavigate();
  const hasRequest = availability.departments.length > 0;
  // 受付中で未提出なら、希望の入力を先に出す
  const first = hasRequest && availability.open && !availability.submittedAt ? 'requests' : 'mine';
  const current = tab === 'requests' && hasRequest ? 'requests' : tab === 'mine' ? 'mine' : first;

  return (
    <Page wide>
      <PageHeader title={T.shiftsTitle} />
      <Tabs
        value={current}
        onValueChange={(v) => void navigate(`/staff/shifts/${v}`, { replace: true })}
      >
        {hasRequest && (
          <TabsList className="w-full sm:w-fit">
            <TabsTrigger value="mine" className="h-11 flex-1 sm:h-9 sm:flex-none">
              {T.shiftsTitle}
            </TabsTrigger>
            <TabsTrigger value="requests" className="h-11 flex-1 sm:h-9 sm:flex-none">
              {T.preferenceTab}
            </TabsTrigger>
          </TabsList>
        )}
        {/* 中身の画面は、それぞれ自分の見出しを持つ。ここでは「シフト」の見出しだけを使う */}
        <EmbeddedPage.Provider value>
          <div className="[&_h1]:sr-only">
            <TabsContent value="mine">
              <MyShifts data={shifts} markedPosts={markedPosts} />
            </TabsContent>
            <TabsContent value="requests">
              <Availability data={availability} />
            </TabsContent>
          </div>
        </EmbeddedPage.Provider>
      </Tabs>
    </Page>
  );
}
