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
import { adjustStock, type Product } from '../api/pos';
import { messageFor } from '../api/messages';

const reasons = [
  { value: 'restock', label: '仕込みの追加' },
  { value: 'waste', label: '廃棄' },
  { value: 'correct', label: '訂正' },
] as const;
type Reason = (typeof reasons)[number]['value'];

/** 残数の増減（21-FR-13）。増やす（＋）か減らす（−）と、理由を選ぶ。理由と人・時刻は記録に残る */
export function StockDialog({
  shopId,
  product,
  onClose,
  onSaved,
}: {
  shopId: string;
  product: Product;
  onClose: () => void;
  onSaved: () => void;
}) {
  const [delta, setDelta] = useState('1');
  const [reason, setReason] = useState<Reason>('restock');
  const [saving, setSaving] = useState(false);
  const n = Number(delta);
  const valid = Number.isInteger(n) && n !== 0 && Math.abs(n) <= 100000;

  async function save() {
    setSaving(true);
    try {
      await adjustStock(shopId, product.id, n, reason);
      toast.success('残数を変更しました', {
        description: `${product.name}の残り ${(product.stock ?? 0) + n}`,
      });
      onSaved();
      onClose();
    } catch (e) {
      toast.error(messageFor(e));
    } finally {
      setSaving(false);
    }
  }

  return (
    <Dialog open onOpenChange={(open) => !open && onClose()}>
      <DialogContent>
        <DialogTitle>{product.name}の残数</DialogTitle>
        <DialogDescription>今の残り: {product.stock ?? '数えていません'}</DialogDescription>
        <Field>
          <FieldLabel>増減（負の数で減らす）</FieldLabel>
          <Input
            type="number"
            inputMode="numeric"
            value={delta}
            onChange={(e) => setDelta(e.target.value)}
          />
        </Field>
        <Field>
          <FieldLabel>理由</FieldLabel>
          <Select value={reason} onValueChange={(v) => v && setReason(v)}>
            <SelectTrigger aria-label="理由" className="w-full">
              <SelectValue />
            </SelectTrigger>
            <SelectContent>
              {reasons.map((r) => (
                <SelectItem key={r.value} value={r.value}>
                  {r.label}
                </SelectItem>
              ))}
            </SelectContent>
          </Select>
        </Field>
        <DialogFooter>
          <Button variant="outline" onClick={onClose}>
            やめる
          </Button>
          <Button disabled={!valid || saving} onClick={() => void save()}>
            変更
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  );
}
