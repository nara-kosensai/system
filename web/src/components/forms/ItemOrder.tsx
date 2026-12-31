import { TEXTS } from '@/lib/texts';
import { useState } from 'react';
import {
  DndContext,
  KeyboardSensor,
  MouseSensor,
  TouchSensor,
  closestCenter,
  useSensor,
  useSensors,
  type Announcements,
  type DragEndEvent,
} from '@dnd-kit/core';
import {
  SortableContext,
  sortableKeyboardCoordinates,
  useSortable,
  verticalListSortingStrategy,
} from '@dnd-kit/sortable';
import { CSS } from '@dnd-kit/utilities';
import {
  Button,
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuTrigger,
  Input,
  cn,
} from '@kosensai/ui';
import { GripVertical, Plus } from 'lucide-react';
import {
  ITEM_TYPES,
  ITEM_TYPE_LABELS,
  itemsOfRows,
  moveRow,
  newItem,
  orderRows,
  type EditorSection,
  type FormItem,
  type ItemType,
  type OrderRow,
} from '@/lib/forms/items';

const T = TEXTS.formsItemOrder;

const typeOf = (item: FormItem) => (item.type === 'json' ? '' : ITEM_TYPE_LABELS[item.type]);
const nameOf = (item: FormItem) => item.title.trim() || T.unnamedItem(typeOf(item));
const labelOf = (row: OrderRow) =>
  row.kind === 'item' ? nameOf(row.item) : row.section.title.trim() || T.sectionNameOf(row.number);

/**
 * 項目の並べ替え。項目名だけを並べ、行をつかんで動かす（セクションもまたげる）。行の間に新しい項目を挿入できる。
 * マウスはそのまま、タッチは長押しでつかむ（すぐ動かすと画面のスクロール）。キーボードはスペースでつかんで矢印で動かす。
 */
export function ItemOrder({
  items,
  sections,
  onChange,
  published = false,
  original,
}: {
  items: FormItem[];
  sections: EditorSection[];
  onChange: (items: FormItem[]) => void;
  published?: boolean;
  /** 公開した版の項目の名前（新しい名前と重ならないようにする） */
  original?: ReadonlySet<string>;
}) {
  const [dragging, setDragging] = useState(false);
  /** 挿入したばかりで、名前を入れている項目 */
  const [naming, setNaming] = useState<string | null>(null);
  const sensors = useSensors(
    useSensor(MouseSensor, { activationConstraint: { distance: 4 } }),
    useSensor(TouchSensor, { activationConstraint: { delay: 200, tolerance: 8 } }),
    useSensor(KeyboardSensor, { coordinateGetter: sortableKeyboardCoordinates }),
  );
  const rows = orderRows(items, sections);
  const at = (id: string | number | undefined) => rows.findIndex((r) => r.id === id);
  const nameAt = (id: string | number) => {
    const row = rows[at(id)];
    return row ? labelOf(row) : '';
  };

  const insert = (index: number, type: ItemType) => {
    const item = newItem(items, type, { published, avoid: original });
    const row: OrderRow = { kind: 'item', id: `item:${item.key}`, item };
    onChange(itemsOfRows([...rows.slice(0, index), row, ...rows.slice(index)]));
    setNaming(item.key);
  };
  const end = ({ active, over }: DragEndEvent) => {
    setDragging(false);
    if (!over || active.id === over.id) return;
    onChange(itemsOfRows(moveRow(rows, String(active.id), String(over.id))));
  };
  const announcements: Announcements = {
    onDragStart: ({ active }) => T.announceGrab(nameAt(active.id)),
    onDragOver: ({ active, over }) =>
      over ? T.announceOver(nameAt(active.id), nameAt(over.id)) : undefined,
    onDragEnd: ({ active }) => T.announceDrop(nameAt(active.id)),
    onDragCancel: ({ active }) => T.announceCancel(nameAt(active.id)),
  };

  return (
    <div className="space-y-1">
      <p className="text-muted-foreground text-sm">{T.dragHint}</p>
      {sections.length === 0 && (
        <Insert label={T.insertAtStart} hidden={dragging} onPick={(t) => insert(0, t)} />
      )}
      <DndContext
        sensors={sensors}
        collisionDetection={closestCenter}
        accessibility={{
          announcements,
          screenReaderInstructions: {
            draggable: T.keyboardDragInstructions,
          },
        }}
        onDragStart={() => setDragging(true)}
        onDragCancel={() => setDragging(false)}
        onDragEnd={end}
      >
        <SortableContext items={rows.map((r) => r.id)} strategy={verticalListSortingStrategy}>
          <ol aria-label={T.itemOrderList}>
            {rows.map((row, i) => (
              <Row
                key={row.id}
                row={row}
                naming={row.kind === 'item' && row.item.key === naming}
                onName={(title) =>
                  row.kind === 'item' &&
                  onChange(items.map((it) => (it.key === row.item.key ? { ...it, title } : it)))
                }
                onNamed={() => setNaming(null)}
              >
                <Insert
                  label={TEXTS.formFields.insertAfter(labelOf(row))}
                  hidden={dragging}
                  onPick={(t) => insert(i + 1, t)}
                />
              </Row>
            ))}
          </ol>
        </SortableContext>
      </DndContext>
    </div>
  );
}

function Row({
  row,
  naming,
  onName,
  onNamed,
  children,
}: {
  row: OrderRow;
  naming: boolean;
  onName: (title: string) => void;
  onNamed: () => void;
  children: React.ReactNode;
}) {
  // セクションの見出しは動かさない（落とす先にはなる）
  const { attributes, listeners, setNodeRef, transform, transition, isDragging } = useSortable({
    id: row.id,
    disabled: { draggable: row.kind === 'section' || naming },
  });
  return (
    <li
      ref={setNodeRef}
      style={{ transform: CSS.Translate.toString(transform), transition }}
      className={cn('min-w-0', isDragging && 'relative z-10')}
    >
      {row.kind === 'section' ? (
        <h3 className="border-b pt-3 pb-1 text-sm font-bold break-words">{labelOf(row)}</h3>
      ) : naming ? (
        <Input
          autoFocus
          aria-label={T.itemNameLabel}
          placeholder={T.itemNamePlaceholder(typeOf(row.item))}
          className="h-11"
          value={row.item.title}
          onChange={(e) => onName(e.target.value)}
          onBlur={onNamed}
          onKeyDown={(e) => {
            // 変換の確定の Enter では閉じない
            if (e.key === 'Enter' && !e.nativeEvent.isComposing) e.currentTarget.blur();
          }}
        />
      ) : (
        <button
          type="button"
          {...attributes}
          {...listeners}
          aria-roledescription={T.sortableItem}
          className={cn(
            'bg-card focus-visible:outline-ring flex min-h-11 w-full cursor-grab touch-manipulation items-center gap-2 rounded-lg border px-3 py-2 text-left text-sm select-none focus-visible:outline-2 focus-visible:outline-offset-2',
            isDragging && 'cursor-grabbing shadow-lg',
          )}
        >
          <GripVertical aria-hidden className="text-muted-foreground size-4 shrink-0" />
          <span
            className={cn('min-w-0 break-words', !row.item.title.trim() && 'text-muted-foreground')}
          >
            {nameOf(row.item)}
          </span>
        </button>
      )}
      {children}
    </li>
  );
}

/** 行の間の「＋」。種類を選ぶと、その位置に項目を足す（つかんでいる間は隠す。高さは残す） */
function Insert({
  label,
  hidden,
  onPick,
}: {
  label: string;
  hidden: boolean;
  onPick: (t: ItemType) => void;
}) {
  return (
    <div className={cn('group flex items-center gap-2', hidden && 'invisible')}>
      <span aria-hidden className="group-hover:bg-border h-px flex-1" />
      <DropdownMenu>
        <DropdownMenuTrigger
          render={
            <Button
              variant="ghost"
              size="icon"
              className="text-muted-foreground h-8 w-16 sm:h-7"
              aria-label={label}
            />
          }
        >
          <Plus aria-hidden />
        </DropdownMenuTrigger>
        {/* 選んだあとは、足した項目の名前の欄へ移るので、フォーカスをボタンに戻さない */}
        <DropdownMenuContent align="center" finalFocus={false}>
          {ITEM_TYPES.map((t) => (
            <DropdownMenuItem key={t} onClick={() => onPick(t)}>
              {ITEM_TYPE_LABELS[t]}
            </DropdownMenuItem>
          ))}
        </DropdownMenuContent>
      </DropdownMenu>
      <span aria-hidden className="group-hover:bg-border h-px flex-1" />
    </div>
  );
}
