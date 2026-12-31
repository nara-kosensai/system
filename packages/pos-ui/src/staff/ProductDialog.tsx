import { useState } from 'react';
import {
  Button,
  Checkbox,
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogTitle,
  Field,
  FieldLabel,
  Input,
  Label,
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
  Switch,
  toast,
} from '@kosensai/ui';
import { createProduct, updateProduct, type Category, type Product } from '../api/pos';
import { messageFor } from '../api/messages';
import {
  allergenLabel,
  recommendedAllergens,
  requiredAllergens,
  type Allergen,
} from '../lib/allergens';
import { TEXTS } from '../lib/texts';

const NONE = '__none__';

/** 商品の作成・変更（価格は委員会の固定で変えられないことがある）。変更は読んだ版（If-Match）で送る */
export function ProductDialog({
  shopId,
  product,
  categories,
  priceLocked,
  onClose,
  onSaved,
}: {
  shopId: string;
  product: Product | null;
  categories: Category[];
  priceLocked: boolean;
  onClose: () => void;
  onSaved: () => void;
}) {
  const isNew = product === null;
  const [name, setName] = useState(product?.name ?? '');
  const [price, setPrice] = useState(String(product?.price ?? ''));
  const [categoryId, setCategoryId] = useState(product?.categoryId ?? NONE);
  const [needsKitchen, setNeedsKitchen] = useState(product?.needsKitchen ?? true);
  const [mobile, setMobile] = useState(product?.mobile ?? true);
  const [visible, setVisible] = useState(product?.visible ?? true);
  const [counting, setCounting] = useState(product?.stock != null);
  // null は未登録。来場者には「未登録」と出る（該当なしの空とは区別する）
  const [allergens, setAllergens] = useState<Allergen[] | null>(product?.allergens ?? null);
  const [saving, setSaving] = useState(false);

  const priceNumber = Number(price);
  const valid =
    name.trim() !== '' &&
    Number.isInteger(priceNumber) &&
    priceNumber >= 0 &&
    priceNumber <= 100000;

  async function save() {
    setSaving(true);
    try {
      const category = categoryId === NONE ? undefined : categoryId;
      if (product === null) {
        await createProduct(shopId, {
          name: name.trim(),
          price: priceNumber,
          categoryId: category,
          needsKitchen,
          mobile,
          visible,
          ...(counting ? { stock: 0 } : {}),
          ...(allergens ? { allergens } : {}),
        });
      } else {
        await updateProduct(shopId, product.id, product.version, {
          name: name.trim(),
          ...(priceLocked ? {} : { price: priceNumber }),
          categoryId: category,
          clearCategory: category === undefined,
          needsKitchen,
          mobile,
          visible,
          ...(allergens ? { allergens } : { clearAllergens: true }),
          ...(counting !== (product.stock != null) ? { counting } : {}),
        });
      }
      toast.success(isNew ? '商品を追加しました' : '商品を変更しました');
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
      <DialogContent className="max-h-[90dvh] overflow-y-auto">
        <DialogTitle>{isNew ? '商品を追加' : `${product.name}を変更`}</DialogTitle>
        <DialogDescription>価格は税込み（円）。</DialogDescription>
        <Field>
          <FieldLabel>商品名</FieldLabel>
          <Input value={name} maxLength={40} onChange={(e) => setName(e.target.value)} />
        </Field>
        <Field>
          <FieldLabel>価格（円）</FieldLabel>
          <Input
            type="number"
            inputMode="numeric"
            min={0}
            max={100000}
            value={price}
            disabled={priceLocked && !isNew}
            onChange={(e) => setPrice(e.target.value)}
          />
          {priceLocked && !isNew && (
            <p className="text-sm text-text-2">委員会が価格を固定中のため変更不可。</p>
          )}
        </Field>
        <Field>
          <FieldLabel>分類</FieldLabel>
          <Select value={categoryId} onValueChange={(v) => v && setCategoryId(v)}>
            <SelectTrigger aria-label="分類" className="w-full">
              <SelectValue />
            </SelectTrigger>
            <SelectContent>
              <SelectItem value={NONE}>分類なし</SelectItem>
              {categories.map((c) => (
                <SelectItem key={c.id} value={c.id}>
                  {c.name}
                </SelectItem>
              ))}
            </SelectContent>
          </Select>
        </Field>
        <ToggleRow
          id="p-kitchen"
          label="調理が要る"
          checked={needsKitchen}
          onChange={setNeedsKitchen}
        />
        <ToggleRow
          id="p-mobile"
          label="モバイルオーダーで出す"
          checked={mobile}
          onChange={setMobile}
        />
        <ToggleRow id="p-visible" label="メニューに出す" checked={visible} onChange={setVisible} />
        <ToggleRow
          id="p-count"
          label="在庫を数える（残数を管理）"
          checked={counting}
          onChange={setCounting}
        />
        <ToggleRow
          id="p-allergens"
          label={TEXTS.products.allergenToggle}
          checked={allergens !== null}
          onChange={(on) => setAllergens(on ? (product?.allergens ?? []) : null)}
        />
        {allergens === null ? (
          <p className="text-sm text-text-2">
            未登録の間、メニューに「アレルゲン未登録」と出ます。
          </p>
        ) : (
          <>
            <AllergenChecks
              title="特定原材料"
              items={requiredAllergens}
              value={allergens}
              onChange={setAllergens}
            />
            <AllergenChecks
              title="特定原材料に準ずるもの"
              items={recommendedAllergens}
              value={allergens}
              onChange={setAllergens}
            />
            {allergens.length === 0 && (
              <p className="text-sm text-text-2">何も選ばず保存すると「該当なし」と出ます。</p>
            )}
          </>
        )}
        <DialogFooter>
          <Button variant="outline" onClick={onClose}>
            やめる
          </Button>
          <Button disabled={!valid || saving} onClick={() => void save()}>
            {TEXTS.common.save}
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  );
}

function AllergenChecks({
  title,
  items,
  value,
  onChange,
}: {
  title: string;
  items: readonly Allergen[];
  value: Allergen[];
  onChange: (v: Allergen[]) => void;
}) {
  return (
    <fieldset className="grid grid-cols-2 gap-2 sm:grid-cols-3">
      <legend className="mb-2 text-sm font-medium">{title}</legend>
      {items.map((a) => (
        <div key={a} className="flex items-center gap-2">
          <Checkbox
            id={`al-${a}`}
            checked={value.includes(a)}
            onCheckedChange={(on) => onChange(on ? [...value, a] : value.filter((x) => x !== a))}
          />
          <Label htmlFor={`al-${a}`}>{allergenLabel[a]}</Label>
        </div>
      ))}
    </fieldset>
  );
}

function ToggleRow({
  id,
  label,
  checked,
  onChange,
  disabled,
}: {
  id: string;
  label: string;
  checked: boolean;
  onChange: (v: boolean) => void;
  disabled?: boolean;
}) {
  return (
    <div className="flex items-center justify-between gap-3">
      <Label htmlFor={id}>{label}</Label>
      <Switch id={id} checked={checked} onCheckedChange={onChange} disabled={disabled} />
    </div>
  );
}
