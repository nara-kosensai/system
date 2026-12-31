import { PersonAvatar } from '@/components/PersonAvatar';
import { useMemo } from 'react';
import { Link, useLoaderData, useLocation, useNavigate, useRevalidator } from 'react-router';
import {
  adminApi,
  type ActivationData,
  type AdminUser,
  type AvailabilityData,
  type BuddycomState,
  type Department,
  type InputStatus,
  type Unit,
} from '../api';
import { ActivationBadge } from '@/components/activation';
import { EmbeddedPage, Page, PageHeader } from '@/components/Page';
import { PersonAccount } from '@/components/PersonAccount';
import { UserActivation } from '@/components/UserActivation';
import { placeName, roleText, UserForm } from '@/components/UserForm';
import {
  Badge,
  Button,
  Card,
  CardContent,
  CardHeader,
  CardTitle,
  Tabs,
  TabsContent,
  TabsList,
  TabsTrigger,
} from '@kosensai/ui';
import { mdhm } from '@/lib/datetime';
import { GROUP_LABEL } from '@/lib/groups';
import { useQueryParam } from '@/lib/useQueryParam';
import { Availability } from './Availability';
import { TEXTS } from '@/lib/texts';

const T = TEXTS.adminUserDetail;

export type AdminUserDetailData = {
  user: AdminUser;
  departments: Department[];
  units: Unit[];
  activation: ActivationData['users'][number] | undefined;
  /** 希望入力の状況（受付の設定がないときは null） */
  input: InputStatus | null;
  /** Buddycom の表示状況（取得できなかったときは null） */
  buddycom: { state: BuddycomState; firstViewedAt: string | null } | null;
  /** シフトの希望（取得できなかったときは null） */
  availability: AvailabilityData | null;
};

const BUDDYCOM: Record<BuddycomState, string> = {
  none: T.buddycomNone,
  unviewed: T.buddycomUnviewed,
  viewed: T.buddycomViewed,
};

/**
 * ユーザー1人分の画面。基本情報・所属と役職・アクティベート・Buddycom と、シフト希望（?tab=availability）を
 * 1か所にまとめる
 */
export function AdminUserDetail() {
  const { user, departments, units, activation, input, buddycom, availability } =
    useLoaderData<AdminUserDetailData>();
  const { revalidate } = useRevalidator();
  const navigate = useNavigate();
  const { key } = useLocation();
  const [tabParam, setTab] = useQueryParam('tab');
  const tab = tabParam === 'availability' && availability ? 'availability' : 'profile';
  const back = () => void (key === 'default' ? navigate('/admin/people') : navigate(-1));
  const places = useMemo(
    () => user.roles.map((r) => roleText(placeName(departments, units, r), r)).join(T.separatorDot),
    [user.roles, departments, units],
  );
  // 所属（執行部・放送部と役職）。高実は部門の所属で決まるので、部門の表記に任せる
  const groups = user.groups.map((g) =>
    g.title ? `${GROUP_LABEL[g.code]}（${g.title}）` : GROUP_LABEL[g.code],
  );

  return (
    <Page wide>
      <PageHeader
        back={{ onClick: back, label: TEXTS.common.backUsers }}
        title={user.name}
        badges={
          <>
            <PersonAvatar personId={user.personId} name={user.name} className="size-9" />
            {user.isAdmin && <Badge variant="secondary">{T.adminBadge}</Badge>}
            {groups.map((g) => (
              <Badge key={g} variant="outline">
                {g}
              </Badge>
            ))}
            {activation && activation.status !== 'active' && <ActivationBadge row={activation} />}
          </>
        }
        note={`${user.email}${places ? T.placesSuffix(places) : ''}`}
      />

      <Tabs value={tab} onValueChange={(v) => setTab(v === 'availability' ? v : null)}>
        {availability && (
          <TabsList className="w-full sm:w-fit">
            <TabsTrigger value="profile" className="h-9 flex-1 sm:flex-none">
              {T.registrationTab}
            </TabsTrigger>
            <TabsTrigger value="availability" className="h-9 flex-1 sm:flex-none">
              {T.shiftRequestTab}
            </TabsTrigger>
          </TabsList>
        )}
        <TabsContent value="profile">
          <div className="grid gap-4 lg:grid-cols-[minmax(0,1fr)_20rem] lg:items-start">
            <Card>
              <CardHeader>
                <CardTitle className="text-base">{T.basicInfoTitle}</CardTitle>
              </CardHeader>
              <CardContent>
                <UserForm
                  key={JSON.stringify(user)}
                  initial={user}
                  departments={departments}
                  units={units}
                  onSaved={() => void revalidate()}
                  onDeleted={() => void navigate('/admin/people', { replace: true })}
                  onCancel={back}
                  save={(u) => adminApi.updateUser(user.id, u)}
                  remove={() => adminApi.deleteUser(user.id)}
                />
              </CardContent>
            </Card>

            <div className="space-y-4">
              <UserActivation
                userId={user.id}
                name={user.name}
                state={activation}
                onChanged={() => void revalidate()}
              />

              <PersonAccount
                email={user.email}
                name={user.name}
                onChanged={() => void revalidate()}
              />

              <Card>
                <CardHeader>
                  <CardTitle className="text-base">{T.shiftCardTitle}</CardTitle>
                </CardHeader>
                <CardContent className="space-y-3">
                  <p className="text-sm">
                    {!input || !input.required
                      ? T.noInputRequiredLabel
                      : input.submittedAt
                        ? T.inputDoneLabel(mdhm(input.submittedAt))
                        : T.inputMissingLabel}
                  </p>
                  <Button asChild variant="outline" className="h-11 w-full sm:h-9">
                    <Link to={`/admin/people/${user.id}?tab=availability`} replace>
                      {T.requestsProxyLink}
                    </Link>
                  </Button>
                </CardContent>
              </Card>

              {buddycom && (
                <Card>
                  <CardHeader>
                    <CardTitle className="text-base">Buddycom</CardTitle>
                  </CardHeader>
                  <CardContent className="space-y-3">
                    <p className="text-sm">
                      {BUDDYCOM[buddycom.state]}
                      {buddycom.firstViewedAt && `（${mdhm(buddycom.firstViewedAt)}）`}
                    </p>
                    {buddycom.state !== 'none' && (
                      <Button asChild variant="outline" className="h-11 w-full sm:h-9">
                        <Link to={`/admin/buddycom?q=${encodeURIComponent(user.name)}`}>
                          {T.openLoginInfoLink}
                        </Link>
                      </Button>
                    )}
                  </CardContent>
                </Card>
              )}
            </div>
          </div>
        </TabsContent>
        {availability && (
          <TabsContent value="availability">
            {/* 見出しは、この画面の氏名だけを使う */}
            <EmbeddedPage.Provider value>
              <div className="[&_h1]:sr-only">
                <Availability data={availability} />
              </div>
            </EmbeddedPage.Provider>
          </TabsContent>
        )}
      </Tabs>
    </Page>
  );
}
