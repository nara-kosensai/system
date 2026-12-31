import { useEffect, useState } from 'react';
import {
  Alert,
  AlertDescription,
  Badge,
  Button,
  Combobox,
  type ComboboxItem,
  Field,
  FieldDescription,
  FieldLabel,
  Input,
  Label,
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
  Switch,
  Table,
  TableBody,
  TableCell,
  TableHead,
  TableHeader,
  TableRow,
  IconButton,
  OtpInput,
  toast,
} from '@kosensai/ui';
import { Trash2Icon } from 'lucide-react';
import {
  ApiFailure,
  createPairing,
  deleteMember,
  cancelStaleOrders,
  listDevices,
  listMembers,
  patchShop,
  putMember,
  revokeDevice,
  type Device,
  type Member,
  type MemberCandidate,
  type Notice,
  type Role,
  type Shop,
  type ShopStatus,
} from '../../api/pos';
import { messageFor } from '../../api/messages';
import { listMemberCandidates, listNotices, markNoticeRead } from '../../api/staff';
import { useLoad } from '../../hooks/useLoad';
import { formatTime } from '../../lib/time';
import { ErrorBlock, LoadingBlock } from '../common';
import { useShopContext } from '../shopContext';
import { TEXTS } from '../../lib/texts';

const statusOptions: { value: ShopStatus; label: string }[] = [
  { value: 'preparing', label: '準備中' },
  { value: 'open', label: '営業中' },
  { value: 'paused', label: '休止（受付を止める）' },
  { value: 'closed', label: '終了' },
];
const purposeOptions = [
  { value: 'register', label: 'レジ' },
  { value: 'kitchen', label: 'キッチン' },
  { value: 'display', label: '呼び出し表示' },
  { value: 'signage', label: 'サイネージ（売れた数）' },
] as const;

/**
 * 店舗の設定（店長）。状態・モバイルの受付・担当者・共用端末（登録コードの発行と取り消し）。
 * 担当（staff）は読むだけ。委員会の固定（locked）は委員会の画面（/staff/:shopId）で変える。
 */
export function SettingsPage() {
  const { shop, setShop } = useShopContext();
  const readOnly = shop.myRole === 'staff';
  return (
    <div className="mx-auto flex max-w-3xl flex-col gap-8 p-4">
      <h1 className="text-xl font-semibold">店舗の設定</h1>
      {readOnly && (
        <Alert>
          <AlertDescription>設定は店長が変更します。担当は閲覧のみです。</AlertDescription>
        </Alert>
      )}
      <ShopSettingsForm shop={shop} onSaved={(next) => setShop(next)} readOnly={readOnly} />
      <NoticesSection shopId={shop.id} />
      <MembersSection shopId={shop.id} readOnly={readOnly} />
      {!readOnly && <DevicesSection shopId={shop.id} />}
    </div>
  );
}

function ShopSettingsForm({
  shop,
  onSaved,
  readOnly,
}: {
  shop: Shop;
  onSaved: (next: Shop) => void;
  readOnly: boolean;
}) {
  const [status, setStatus] = useState<ShopStatus>(shop.status);
  const [mobile, setMobile] = useState(shop.mobileEnabled);
  const [limit, setLimit] = useState(String(shop.mobileQueueLimit ?? 0));
  const [autoServe, setAutoServe] = useState(shop.settings.autoServeNoKitchen);
  const [saving, setSaving] = useState(false);
  const mobileLocked = shop.locked.includes('mobile');

  async function save() {
    setSaving(true);
    try {
      const next = await patchShop(shop.id, shop.version, {
        status,
        mobileEnabled: mobile,
        mobileQueueLimit: Number(limit) || 0,
        settings: { autoServeNoKitchen: autoServe },
      });
      onSaved(next);
      toast.success('設定を保存しました');
    } catch (e) {
      toast.error(messageFor(e));
    } finally {
      setSaving(false);
    }
  }

  return (
    <section aria-labelledby="shop-settings" className="flex flex-col gap-4">
      <h2 id="shop-settings" className="text-base font-semibold">
        状態と受付
      </h2>
      <Field>
        <FieldLabel>店舗の状態</FieldLabel>
        <Select value={status} onValueChange={(v) => v && setStatus(v)} disabled={readOnly}>
          <SelectTrigger aria-label="店舗の状態" className="w-full max-w-sm">
            <SelectValue />
          </SelectTrigger>
          <SelectContent>
            {statusOptions.map((o) => (
              <SelectItem key={o.value} value={o.value}>
                {o.label}
              </SelectItem>
            ))}
          </SelectContent>
        </Select>
      </Field>
      <div className="flex items-center gap-3">
        <Switch
          id="mobile-on"
          checked={mobile}
          onCheckedChange={setMobile}
          disabled={readOnly || mobileLocked}
        />
        <Label htmlFor="mobile-on">モバイルオーダーを受け付ける</Label>
        {mobileLocked && <Badge variant="outline">委員会が固定</Badge>}
      </div>
      <Field className="max-w-xs">
        <FieldLabel>待ちの上限（件）</FieldLabel>
        <Input
          type="number"
          inputMode="numeric"
          min={0}
          max={999}
          value={limit}
          disabled={readOnly}
          onChange={(e) => setLimit(e.target.value)}
        />
        <FieldDescription>
          0で上限なし。待ちがこの件数になるとモバイル受付を自動停止。
        </FieldDescription>
      </Field>
      <div className="flex items-center gap-3">
        <Switch
          id="auto-serve"
          checked={autoServe}
          onCheckedChange={setAutoServe}
          disabled={readOnly}
        />
        <Label htmlFor="auto-serve">調理不要の注文は確定と同時に受け渡し済みにする</Label>
      </div>
      {!readOnly && (
        <div>
          <Button onClick={() => void save()} disabled={saving}>
            {TEXTS.common.save}
          </Button>
        </div>
      )}
      {shop.locked.length > 0 && (
        <p className="text-sm text-text-2">委員会が固定している項目: {shop.locked.join('・')}</p>
      )}
    </section>
  );
}

function MembersSection({ shopId, readOnly }: { shopId: string; readOnly: boolean }) {
  const members = useLoad(() => listMembers(shopId), `${shopId}:members`);
  const [chosen, setChosen] = useState<MemberCandidate | null>(null);
  const [role, setRole] = useState<Role>('staff');

  async function add() {
    if (!chosen) return;
    try {
      await putMember(shopId, chosen.personId, role);
      setChosen(null);
      toast.success(`${chosen.name} を担当者に登録しました`);
      members.reload();
    } catch (e) {
      toast.error(messageFor(e));
    }
  }

  async function remove(m: Member) {
    try {
      await deleteMember(shopId, m.personId);
      members.reload();
    } catch (e) {
      toast.error(messageFor(e));
    }
  }

  return (
    <section aria-labelledby="members" className="flex flex-col gap-4">
      <h2 id="members" className="text-base font-semibold">
        担当者
      </h2>
      {members.error !== undefined ? (
        <ErrorBlock
          error={members.error}
          onRetry={members.reload}
          title="担当者の読み込みに失敗しました"
        />
      ) : members.data === undefined ? (
        <LoadingBlock label="読み込み中…" />
      ) : (
        <Table>
          <TableHeader>
            <TableRow>
              <TableHead>名前</TableHead>
              <TableHead>役割</TableHead>
              <TableHead>
                <span className="sr-only">操作</span>
              </TableHead>
            </TableRow>
          </TableHeader>
          <TableBody>
            {members.data.map((m) => (
              <TableRow key={m.personId}>
                <TableCell>
                  {m.name}
                  <span className="ml-2 text-xs text-text-2">
                    {m.source === 'directory' ? '名簿' : '直接'}
                  </span>
                </TableCell>
                <TableCell>{m.role === 'manager' ? '店長' : '担当'}</TableCell>
                <TableCell>
                  {!readOnly && (
                    <IconButton
                      aria-label={`${m.name}を外す`}
                      variant="ghost"
                      onClick={() => void remove(m)}
                    >
                      <Trash2Icon />
                    </IconButton>
                  )}
                </TableCell>
              </TableRow>
            ))}
          </TableBody>
        </Table>
      )}
      {!readOnly && (
        <form
          className="flex flex-wrap items-end gap-3"
          onSubmit={(e) => {
            e.preventDefault();
            void add();
          }}
        >
          <MemberPicker shopId={shopId} chosen={chosen} onChoose={setChosen} />
          <Field className="w-36">
            <FieldLabel>役割</FieldLabel>
            <Select value={role} onValueChange={(v) => v && setRole(v)}>
              <SelectTrigger aria-label="役割" className="w-full">
                <SelectValue />
              </SelectTrigger>
              <SelectContent>
                <SelectItem value="staff">担当</SelectItem>
                <SelectItem value="manager">店長</SelectItem>
              </SelectContent>
            </Select>
          </Field>
          <Button type="submit" variant="outline" disabled={chosen === null}>
            {TEXTS.common.add}
          </Button>
        </form>
      )}
    </section>
  );
}

/**
 * 担当者を名前・ふりがな・学籍番号で探す（参加の所属の人から。21-FR-02）。
 * 入力のたびに取り直すと重いので、250ms 待ってから探す。
 */
function MemberPicker({
  shopId,
  chosen,
  onChoose,
}: {
  shopId: string;
  chosen: MemberCandidate | null;
  onChoose: (c: MemberCandidate | null) => void;
}) {
  const [query, setQuery] = useState('');
  const [items, setItems] = useState<MemberCandidate[]>([]);
  const [loading, setLoading] = useState(false);

  useEffect(() => {
    const q = query.trim();
    if (q === '') {
      setItems([]);
      setLoading(false);
      return;
    }
    let alive = true;
    setLoading(true);
    const timer = setTimeout(() => {
      listMemberCandidates(shopId, q).then(
        (r) => {
          if (alive) setItems(r);
          if (alive) setLoading(false);
        },
        (e: unknown) => {
          if (alive) setItems([]);
          if (alive) setLoading(false);
          if (alive) toast.error(messageFor(e));
        },
      );
    }, 250);
    return () => {
      alive = false;
      clearTimeout(timer);
    };
  }, [shopId, query]);

  const options: ComboboxItem[] = items.map((c) => ({
    value: c.personId,
    label: c.name,
    hint: c.member ? `${c.email}・登録済み` : c.email,
  }));

  return (
    <Field className="min-w-64 flex-1">
      <FieldLabel htmlFor="member-picker">{TEXTS.settings.memberSearch}</FieldLabel>
      <Combobox
        id="member-picker"
        label={TEXTS.settings.memberSearch}
        placeholder="名前・ふりがな・学籍番号"
        items={options}
        query={query}
        loading={loading}
        onQueryChange={(q) => {
          setQuery(q);
          onChoose(null);
        }}
        onSelect={(item) => {
          const c = items.find((i) => i.personId === item.value) ?? null;
          onChoose(c);
          setQuery(c?.name ?? item.label);
        }}
        emptyText={query.trim() === '' ? '名前・ふりがな・学籍番号で検索' : '参加の人に該当なし'}
      />
      <FieldDescription>
        {chosen
          ? `${chosen.name} を選びました`
          : '参加の所属者から探します。選んで「追加」を押してください。'}
      </FieldDescription>
    </Field>
  );
}

/**
 * お知らせ（委員会から、この店舗の担当の人へ。21-FR-74）。開くと見えたものを既読にする。
 * 未読の数は、人ごとに数える（ほかの担当の既読には影響しない）。
 */
function NoticesSection({ shopId }: { shopId: string }) {
  const notices = useLoad(() => listNotices(shopId), `${shopId}:notices`);

  useEffect(() => {
    const unread: Notice[] = (notices.data?.items ?? []).filter((n) => !n.read);
    if (unread.length === 0) return;
    let alive = true;
    void Promise.all(unread.map((n) => markNoticeRead(shopId, n.id))).then(
      () => {
        if (alive) notices.reload();
      },
      () => undefined,
    );
    return () => {
      alive = false;
    };
    // 取り直した一覧のうち、未読だけを既読にする（一覧の取り直しで再び呼ばれる）
  }, [shopId, notices.data]);

  return (
    <section aria-labelledby="notices" className="flex flex-col gap-3">
      <h2 id="notices" className="text-base font-semibold">
        お知らせ
        {notices.data !== undefined && notices.data.unread > 0 && (
          <Badge variant="outline" className="ml-2">
            {TEXTS.settings.unread(notices.data.unread)}
          </Badge>
        )}
      </h2>
      {notices.error !== undefined ? (
        <ErrorBlock
          error={notices.error}
          onRetry={notices.reload}
          title="お知らせの読み込みに失敗しました"
        />
      ) : notices.data === undefined ? (
        <LoadingBlock label="読み込み中…" />
      ) : notices.data.items.length === 0 ? (
        <p className="text-sm text-text-2">お知らせなし。</p>
      ) : (
        <ul className="flex flex-col gap-2">
          {notices.data.items.map((n) => (
            <li key={n.id} className="rounded-md border p-3">
              <p className="font-medium">
                {n.title} {!n.read && <Badge variant="outline">未読</Badge>}
              </p>
              <p className="whitespace-pre-wrap text-sm">{n.body}</p>
              <p className="text-xs text-text-2">{formatTime(n.createdAt)}</p>
            </li>
          ))}
        </ul>
      )}
    </section>
  );
}

function DevicesSection({ shopId }: { shopId: string }) {
  const devices = useLoad(() => listDevices(shopId), `${shopId}:devices`);
  const [purpose, setPurpose] = useState<(typeof purposeOptions)[number]['value']>('register');
  const [name, setName] = useState('');
  const [issued, setIssued] = useState<{ code: string; expiresAt: string } | null>(null);

  async function issue() {
    try {
      const r = await createPairing(shopId, purpose, name.trim());
      setIssued(r);
      setName('');
      devices.reload();
    } catch (e) {
      toast.error(messageFor(e));
    }
  }

  async function revoke(d: Device) {
    try {
      await revokeDevice(shopId, d.id);
      devices.reload();
    } catch (e) {
      toast.error(messageFor(e));
    }
  }

  async function staleCancel() {
    try {
      const r = await cancelStaleOrders(shopId, 30);
      toast.success(`${r.cancelled}件の注文を取り消しました`);
    } catch (e) {
      if (e instanceof ApiFailure && e.status === 403) toast.error('この操作は店長のみ可能です');
      else toast.error(messageFor(e));
    }
  }

  return (
    <section aria-labelledby="devices" className="flex flex-col gap-4">
      <h2 id="devices" className="text-base font-semibold">
        共用端末（レジ・キッチン・呼び出し表示）
      </h2>
      <p className="text-sm text-text-2">
        登録コードは10分間に1回だけ使えます。端末は商品・価格・設定を変更不可。
      </p>
      <div className="flex flex-wrap items-end gap-3">
        <Field className="w-40">
          <FieldLabel>用途</FieldLabel>
          <Select value={purpose} onValueChange={(v) => v && setPurpose(v)}>
            <SelectTrigger aria-label="端末の用途" className="w-full">
              <SelectValue />
            </SelectTrigger>
            <SelectContent>
              {purposeOptions.map((o) => (
                <SelectItem key={o.value} value={o.value}>
                  {o.label}
                </SelectItem>
              ))}
            </SelectContent>
          </Select>
        </Field>
        <Field className="w-48">
          <FieldLabel>端末の名前</FieldLabel>
          <Input
            value={name}
            maxLength={30}
            placeholder="例: レジ1"
            onChange={(e) => setName(e.target.value)}
          />
        </Field>
        <Button onClick={() => void issue()} disabled={name.trim() === ''}>
          登録コードを発行
        </Button>
      </div>
      {issued && (
        <div className="flex flex-col gap-2 rounded-lg border p-4">
          <p className="text-sm">
            端末の「共用端末の登録」にこの6桁を入力してください（{formatTime(issued.expiresAt)}{' '}
            まで）。
          </p>
          <OtpInput label="登録コード" value={issued.code} onChange={() => undefined} disabled />
        </div>
      )}
      {devices.error !== undefined ? (
        <ErrorBlock
          error={devices.error}
          onRetry={devices.reload}
          title="端末の読み込みに失敗しました"
        />
      ) : devices.data === undefined ? (
        <LoadingBlock label="読み込み中…" />
      ) : (
        <Table>
          <TableHeader>
            <TableRow>
              <TableHead>名前</TableHead>
              <TableHead>用途</TableHead>
              <TableHead>最後の利用</TableHead>
              <TableHead>
                <span className="sr-only">操作</span>
              </TableHead>
            </TableRow>
          </TableHeader>
          <TableBody>
            {devices.data.map((d) => (
              <TableRow key={d.id}>
                <TableCell>{d.name}</TableCell>
                <TableCell>
                  {purposeOptions.find((o) => o.value === d.purpose)?.label ?? d.purpose}
                </TableCell>
                <TableCell>{d.lastSeenAt ? formatTime(d.lastSeenAt) : '未使用'}</TableCell>
                <TableCell>
                  {d.revokedAt ? (
                    <Badge variant="outline">取消済み</Badge>
                  ) : (
                    <Button variant="outline" size="sm" onClick={() => void revoke(d)}>
                      取り消す
                    </Button>
                  )}
                </TableCell>
              </TableRow>
            ))}
          </TableBody>
        </Table>
      )}
      <div>
        <Button variant="outline" onClick={() => void staleCancel()}>
          受取なしのまま30分経過したモバイル注文を取消
        </Button>
      </div>
    </section>
  );
}
