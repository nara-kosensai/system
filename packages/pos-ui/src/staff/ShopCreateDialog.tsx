import { useState } from 'react';
import {
  Button,
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogTitle,
  Field,
  FieldLabel,
  Input,
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
  toast,
} from '@kosensai/ui';
import { createShop, listShopParticipations } from '../api/pos';
import { messageFor } from '../api/messages';
import { useLoad } from '../hooks/useLoad';
import { TEXTS } from '../lib/texts';

/** QR の URL に使う短いコード（英数字とハイフン）。サーバーの検査と合わせる */
const CODE_RE = /^[A-Za-z0-9-]{1,32}$/;
/** 参加を選ばないときの値（Select は空の値を扱えないため） */
const NONE = 'none';

/**
 * 模擬店のレジの店舗を作る（委員会。21-FR-75）。
 * 参加は一覧から選ぶ。販売届の取り込みには、店舗が参加に結びついている必要がある。
 */
export function ShopCreateDialog({
  onClose,
  onCreated,
}: {
  onClose: () => void;
  onCreated: () => void;
}) {
  const participations = useLoad(listShopParticipations, 'shop-participations');
  const [code, setCode] = useState('');
  const [name, setName] = useState('');
  const [place, setPlace] = useState('');
  const [participationId, setParticipationId] = useState(NONE);
  const [saving, setSaving] = useState(false);

  const codeOk = CODE_RE.test(code);
  const nameOk = name.trim() !== '' && name.trim().length <= 40;
  const canSave = codeOk && nameOk && !saving;
  const selected = participations.data?.find((p) => p.id === participationId);

  async function save() {
    setSaving(true);
    try {
      const pl = place.trim();
      const shop = await createShop({
        code,
        name: name.trim(),
        ...(pl ? { place: pl } : {}),
        ...(selected ? { participationId: selected.id } : {}),
      });
      toast.success(`${shop.name}を作りました`, { description: `QR のコード: ${shop.code}` });
      onCreated();
      onClose();
    } catch (e) {
      toast.error(messageFor(e));
    } finally {
      setSaving(false);
    }
  }

  return (
    <Dialog open onOpenChange={(open) => !open && onClose()}>
      <DialogContent className="max-h-[90dvh] overflow-y-auto">
        <DialogTitle>店舗を作る</DialogTitle>
        <DialogDescription>
          店舗ごとに、QR のコードは重ならないようにしてください。
        </DialogDescription>
        <form
          className="flex flex-col gap-3"
          onSubmit={(e) => {
            e.preventDefault();
            if (canSave) void save();
          }}
        >
          <Field>
            <FieldLabel>{TEXTS.shopCreate.nameLabel}</FieldLabel>
            <Input value={name} maxLength={40} onChange={(e) => setName(e.target.value)} />
          </Field>
          <Field>
            <FieldLabel>{TEXTS.shopCreate.codeLabel}</FieldLabel>
            <Input
              value={code}
              maxLength={32}
              placeholder="例: takoyaki-1"
              aria-invalid={code !== '' && !codeOk}
              onChange={(e) => setCode(e.target.value)}
            />
            <p className="text-xs text-text-2">
              英数字とハイフン（32字まで）。来場者の URL に使います。
            </p>
          </Field>
          <Field>
            <FieldLabel>場所（任意）</FieldLabel>
            <Input value={place} maxLength={60} onChange={(e) => setPlace(e.target.value)} />
          </Field>
          <Field>
            <FieldLabel>参加（任意）</FieldLabel>
            <Select
              value={participationId}
              onValueChange={(v) => v && setParticipationId(v)}
              disabled={participations.data === undefined}
            >
              <SelectTrigger aria-label="参加" className="w-full">
                <SelectValue
                  placeholder={
                    participations.error !== undefined ? '読み込めませんでした' : '読み込み中…'
                  }
                />
              </SelectTrigger>
              <SelectContent>
                <SelectItem value={NONE}>なし</SelectItem>
                {(participations.data ?? []).map((p) => (
                  <SelectItem key={p.id} value={p.id}>
                    {p.organizationName}・{p.name}（{p.fiscalYearName}）
                  </SelectItem>
                ))}
              </SelectContent>
            </Select>
            <p className="text-xs text-text-2">販売届の取り込みには、参加を選ぶ必要があります。</p>
          </Field>
          <DialogFooter>
            <Button type="button" variant="outline" onClick={onClose}>
              やめる
            </Button>
            <Button type="submit" disabled={!canSave}>
              {saving ? '作成中…' : TEXTS.shopCreate.submit}
            </Button>
          </DialogFooter>
        </form>
      </DialogContent>
    </Dialog>
  );
}
