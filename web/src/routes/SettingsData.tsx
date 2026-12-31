import { useState } from 'react';
import { useLoaderData } from 'react-router';
import { Notice, Page, PageHeader, Stat } from '@/components/Page';
import { Button } from '@kosensai/ui';
import { downloadMyData, type MyData } from '@/lib/settings';
import { TEXTS } from '@/lib/texts';

const T = TEXTS.settingsData;

/** 自分のデータ（19-FR-64）。本人の情報だけを、JSON のファイルで受け取る */
export function SettingsData() {
  const loaded = useLoaderData<{ data: MyData }>().data;
  const [data] = useState(loaded);
  return (
    <Page width="mid">
      <PageHeader title={T.myDataTitle} back={{ to: '/settings', label: T.dataBackToSettings }} />
      <Notice kind="info">
        <p>{T.dataExportDescription}</p>
      </Notice>
      <dl className="grid grid-cols-2 gap-3">
        <Stat label={T.membershipHistoryLabel} value={data.terms.length} />
        <Stat label={TEXTS.common.submit} value={data.submissions.length} />
      </dl>
      <Button className="h-11 w-full sm:w-auto" onClick={() => downloadMyData(data)}>
        {T.downloadButton}
      </Button>
    </Page>
  );
}
