import { useRef, useState } from 'react';
import {
  Button,
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogTitle,
  IconButton,
  toast,
} from '@kosensai/ui';
import { ArrowDownIcon, ArrowUpIcon, GripVerticalIcon } from 'lucide-react';
import { sortProducts, type Product } from '../api/pos';
import { messageFor } from '../api/messages';
import { indexAt, moveItem } from '../lib/reorder';
import { TEXTS } from '../lib/texts';

/**
 * 商品の並び替え（21-FR-15）。つまみのドラッグ（指でもマウスでも）か、上下のボタン（キーボード・読み上げ）で動かし、まとめて保存する。
 */
export function SortDialog({
  shopId,
  products,
  onClose,
  onSaved,
}: {
  shopId: string;
  products: Product[];
  onClose: () => void;
  onSaved: () => void;
}) {
  const [items, setItems] = useState(products);
  const [dragging, setDragging] = useState<string | null>(null);
  const [saving, setSaving] = useState(false);
  const listRef = useRef<HTMLUListElement>(null);

  function dragTo(id: string, y: number) {
    const rows = Array.from(listRef.current?.children ?? []).map((el) =>
      el.getBoundingClientRect(),
    );
    if (rows.length === 0) return;
    const to = indexAt(y, rows);
    setItems((prev) => {
      const from = prev.findIndex((p) => p.id === id);
      return from === to ? prev : moveItem(prev, from, to);
    });
  }

  async function save() {
    setSaving(true);
    try {
      await sortProducts(
        shopId,
        items.map((p) => p.id),
      );
      toast.success('並び順を変更しました');
      onClose();
    } catch (e) {
      toast.error(messageFor(e));
    } finally {
      setSaving(false);
      onSaved();
    }
  }

  return (
    <Dialog open onOpenChange={(open) => !open && onClose()}>
      <DialogContent>
        <DialogTitle>商品を並び替える</DialogTitle>
        <DialogDescription>レジとモバイルのメニューに、この順で出ます。</DialogDescription>
        <ul
          ref={listRef}
          className="flex max-h-[60dvh] flex-col overflow-y-auto rounded-lg border"
          onPointerMove={(e) => dragging !== null && dragTo(dragging, e.clientY)}
          onPointerUp={() => setDragging(null)}
          onPointerCancel={() => setDragging(null)}
        >
          {items.map((p, i) => (
            <li
              key={p.id}
              className={`flex items-center gap-2 border-b p-2 last:border-b-0 ${dragging === p.id ? 'bg-muted' : ''}`}
            >
              <span
                aria-hidden="true"
                className="cursor-grab touch-none p-2 text-text-2"
                onPointerDown={(e) => {
                  e.preventDefault();
                  // 行は並び替えで DOM を移るので、捕捉は動かない一覧で受ける（行で受けると、移った時に外れる）
                  listRef.current?.setPointerCapture(e.pointerId);
                  setDragging(p.id);
                }}
              >
                <GripVerticalIcon className="size-5" />
              </span>
              <span className="min-w-0 flex-1 truncate">{p.name}</span>
              <IconButton
                aria-label={TEXTS.sortDialog.moveUp(p.name)}
                variant="ghost"
                disabled={i === 0}
                onClick={() => setItems(moveItem(items, i, i - 1))}
              >
                <ArrowUpIcon />
              </IconButton>
              <IconButton
                aria-label={`${p.name}を下へ`}
                variant="ghost"
                disabled={i === items.length - 1}
                onClick={() => setItems(moveItem(items, i, i + 1))}
              >
                <ArrowDownIcon />
              </IconButton>
            </li>
          ))}
        </ul>
        <DialogFooter>
          <Button variant="outline" onClick={onClose}>
            やめる
          </Button>
          <Button disabled={saving} onClick={() => void save()}>
            {TEXTS.common.save}
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  );
}
