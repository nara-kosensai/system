import { useLoaderData } from 'react-router';
import type { MyBuddycom } from '../api';
import { BuddycomCard } from '@/components/BuddycomCard';
import { Empty, Page, PageHeader } from '@/components/Page';
import { TEXTS } from '@/lib/texts';

/** 自分の Buddycom のログイン情報。配布期間外・アカウントなしのときは、そのことだけを出す */
export function StaffBuddycom() {
  const { buddycom } = useLoaderData<{ buddycom: MyBuddycom | null }>();
  return (
    <Page>
      <PageHeader title="Buddycom" />
      {buddycom ? <BuddycomCard data={buddycom} /> : <Empty>{TEXTS.buddycomCard.none}</Empty>}
    </Page>
  );
}
