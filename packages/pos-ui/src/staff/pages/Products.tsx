import { useState } from 'react';
import {
  Badge,
  Button,
  EmptyState,
  Field,
  FieldLabel,
  IconButton,
  Input,
  Table,
  TableBody,
  TableCell,
  TableHead,
  TableHeader,
  TableRow,
  toast,
  AlertDialog,
  AlertDialogAction,
  AlertDialogCancel,
  AlertDialogContent,
  AlertDialogDescription,
  AlertDialogFooter,
  AlertDialogHeader,
  AlertDialogTitle,
} from '@kosensai/ui';
import {
  ArrowUpDownIcon,
  FileDownIcon,
  PackageIcon,
  PencilIcon,
  PlusIcon,
  Trash2Icon,
} from 'lucide-react';
import {
  createCategory,
  deleteCategory,
  deleteProduct,
  getCatalog,
  setSoldOut,
  type Product,
} from '../../api/pos';
import { messageFor } from '../../api/messages';
import { useLoad } from '../../hooks/useLoad';
import { useLive } from '../../hooks/useLive';
import { formatYen } from '../../lib/time';
import { ErrorBlock, LoadingBlock } from '../common';
import { ProductDialog } from '../ProductDialog';
import { StockDialog } from '../StockDialog';
import { SortDialog } from '../SortDialog';
import { SalesNoticeImportDialog } from '../SalesNoticeImportDialog';
import { allergenText } from '../../lib/allergens';
import { useShopContext } from '../shopContext';
import type { PosShopEvents } from '../../api/events';
import { TEXTS } from '../../lib/texts';

/**
 * 商品・在庫（21-FR-10〜13）。品切れは1タップで切り替える（担当も）。価格・商品の追加は店長。
 * 委員会が固定した項目（価格・商品）は、店長の画面で変えられないことを出す。
 */
export function ProductsPage() {
  const { shop, reload: reloadShop } = useShopContext();
  const catalog = useLoad(() => getCatalog(shop.id), shop.id);
  const [editing, setEditing] = useState<Product | 'new' | null>(null);
  const [stockFor, setStockFor] = useState<Product | null>(null);
  const [removing, setRemoving] = useState<Product | null>(null);
  const [sorting, setSorting] = useState(false);
  const [importing, setImporting] = useState(false);
  const [newCategory, setNewCategory] = useState('');
  const [busy, setBusy] = useState(false);

  useLive<PosShopEvents>(`/api/v1/pos/shops/${shop.id}/events`, {
    product: () => catalog.reload(),
    catalog: () => catalog.reload(),
    resync: () => catalog.reload(),
    shop: () => reloadShop(),
  });

  const isStaff = shop.myRole === 'staff';
  const priceLocked = shop.locked.includes('prices');
  const productsLocked = shop.locked.includes('products');

  if (catalog.error !== undefined)
    return (
      <ErrorBlock
        error={catalog.error}
        onRetry={catalog.reload}
        title="商品の読み込みに失敗しました"
      />
    );
  if (catalog.data === undefined) return <LoadingBlock label="読み込み中…" />;
  const { categories, products } = catalog.data;
  const categoryName = (id?: string) => categories.find((c) => c.id === id)?.name ?? '分類なし';

  async function toggleSoldOut(p: Product) {
    setBusy(true);
    try {
      await setSoldOut(shop.id, p.id, !p.soldOut);
      toast.success(`${p.name}を${p.soldOut ? '販売中' : '品切れ'}にしました`);
    } catch (e) {
      toast.error(messageFor(e));
    } finally {
      setBusy(false);
      catalog.reload();
    }
  }

  async function remove(p: Product) {
    try {
      await deleteProduct(shop.id, p.id);
      toast.success('商品を消しました');
      setRemoving(null);
      catalog.reload();
    } catch (e) {
      toast.error(messageFor(e));
    }
  }

  async function addCategory() {
    const name = newCategory.trim();
    if (!name) return;
    try {
      await createCategory(shop.id, name, categories.length + 1);
      setNewCategory('');
      catalog.reload();
    } catch (e) {
      toast.error(messageFor(e));
    }
  }

  async function removeCategory(id: string) {
    try {
      await deleteCategory(shop.id, id);
      catalog.reload();
    } catch (e) {
      toast.error(messageFor(e));
    }
  }

  return (
    <div className="flex flex-col gap-6 p-4">
      <div className="flex flex-wrap items-center justify-between gap-2">
        <h1 className="text-xl font-semibold">商品・在庫</h1>
        {!isStaff && (
          <div className="flex flex-wrap gap-2">
            {products.length > 1 && (
              <Button variant="outline" onClick={() => setSorting(true)}>
                <ArrowUpDownIcon />
                {TEXTS.products.sortButton}
              </Button>
            )}
            <Button
              variant="outline"
              onClick={() => setImporting(true)}
              disabled={productsLocked}
              title={productsLocked ? '委員会が商品を固定中' : undefined}
            >
              <FileDownIcon />
              販売届から取り込む
            </Button>
            <Button
              onClick={() => setEditing('new')}
              disabled={productsLocked}
              title={productsLocked ? '委員会が商品を固定中' : undefined}
            >
              <PlusIcon />
              商品を追加
            </Button>
          </div>
        )}
      </div>
      {(priceLocked || productsLocked) && (
        <p className="rounded-md border border-warning-soft bg-warning-soft px-3 py-2 text-sm text-warning-soft-foreground">
          委員会が{priceLocked ? '価格' : ''}
          {priceLocked && productsLocked ? '・' : ''}
          {productsLocked ? '商品の追加' : ''}を固定中（固定項目は変更不可）。
        </p>
      )}

      {products.length === 0 ? (
        <EmptyState
          icon={<PackageIcon />}
          title="商品なし"
          description="商品を追加すると、レジとモバイルのメニューに出ます。"
          action={
            !isStaff ? (
              <Button onClick={() => setEditing('new')} disabled={productsLocked}>
                商品を追加
              </Button>
            ) : undefined
          }
        />
      ) : (
        <Table stack>
          <TableHeader>
            <TableRow>
              <TableHead>商品</TableHead>
              <TableHead>分類</TableHead>
              <TableHead className="text-right">価格</TableHead>
              <TableHead>在庫</TableHead>
              <TableHead>販売</TableHead>
              <TableHead>
                <span className="sr-only">操作</span>
              </TableHead>
            </TableRow>
          </TableHeader>
          <TableBody>
            {products.map((p) => (
              <TableRow key={p.id}>
                <TableCell data-label="商品" className="font-medium">
                  {p.name}
                  {!p.visible && (
                    <Badge variant="outline" className="ml-2">
                      非表示
                    </Badge>
                  )}
                  <p className="text-xs font-normal whitespace-normal text-text-2">
                    {allergenText(p.allergens)}
                  </p>
                </TableCell>
                <TableCell data-label="分類">{categoryName(p.categoryId)}</TableCell>
                <TableCell data-label="価格" className="text-right tabular-nums">
                  {formatYen(p.price)}
                </TableCell>
                <TableCell data-label="在庫" className="tabular-nums">
                  {p.stock == null ? '数えない' : `残り ${p.stock}`}
                  {p.stock != null && (
                    <Button
                      variant="ghost"
                      size="sm"
                      className="ml-2"
                      onClick={() => setStockFor(p)}
                    >
                      増減
                    </Button>
                  )}
                </TableCell>
                <TableCell data-label="販売">
                  <Button
                    variant={p.soldOut ? 'destructive' : 'outline'}
                    size="lg"
                    aria-pressed={p.soldOut}
                    disabled={busy}
                    onClick={() => void toggleSoldOut(p)}
                  >
                    {p.soldOut ? '品切れ（押すと販売中）' : '販売中（押すと品切れ）'}
                  </Button>
                </TableCell>
                <TableCell>
                  <div className="flex justify-end gap-1">
                    {!isStaff && (
                      <>
                        <IconButton
                          aria-label={TEXTS.products.editItem(p.name)}
                          variant="ghost"
                          onClick={() => setEditing(p)}
                        >
                          <PencilIcon />
                        </IconButton>
                        <IconButton
                          aria-label={`${p.name}を消す`}
                          variant="ghost"
                          disabled={productsLocked}
                          onClick={() => setRemoving(p)}
                        >
                          <Trash2Icon />
                        </IconButton>
                      </>
                    )}
                  </div>
                </TableCell>
              </TableRow>
            ))}
          </TableBody>
        </Table>
      )}

      {!isStaff && (
        <section aria-labelledby="cat-title" className="flex flex-col gap-3">
          <h2 id="cat-title" className="text-base font-semibold">
            分類（タブ）
          </h2>
          <ul className="flex flex-wrap gap-2">
            {categories.map((c) => (
              <li key={c.id}>
                <Badge variant="secondary" className="gap-1 py-1 text-sm">
                  {c.name}
                  <IconButton
                    aria-label={`${c.name}の分類を消す`}
                    variant="ghost"
                    size="icon-xs"
                    onClick={() => void removeCategory(c.id)}
                  >
                    <Trash2Icon />
                  </IconButton>
                </Badge>
              </li>
            ))}
          </ul>
          <form
            className="flex max-w-md items-end gap-2"
            onSubmit={(e) => {
              e.preventDefault();
              void addCategory();
            }}
          >
            <Field className="flex-1">
              <FieldLabel>新しい分類の名前</FieldLabel>
              <Input
                value={newCategory}
                maxLength={20}
                onChange={(e) => setNewCategory(e.target.value)}
              />
            </Field>
            <Button type="submit" variant="outline" disabled={newCategory.trim() === ''}>
              {TEXTS.common.add}
            </Button>
          </form>
        </section>
      )}

      {editing !== null && (
        <ProductDialog
          shopId={shop.id}
          product={editing === 'new' ? null : editing}
          categories={categories}
          priceLocked={priceLocked}
          onClose={() => setEditing(null)}
          onSaved={() => catalog.reload()}
        />
      )}
      {importing && (
        <SalesNoticeImportDialog
          shopId={shop.id}
          onClose={() => setImporting(false)}
          onImported={() => catalog.reload()}
        />
      )}
      {sorting && (
        <SortDialog
          shopId={shop.id}
          products={products}
          onClose={() => setSorting(false)}
          onSaved={() => catalog.reload()}
        />
      )}
      {stockFor && (
        <StockDialog
          shopId={shop.id}
          product={stockFor}
          onClose={() => setStockFor(null)}
          onSaved={() => catalog.reload()}
        />
      )}
      <AlertDialog open={removing !== null} onOpenChange={(open) => !open && setRemoving(null)}>
        <AlertDialogContent>
          <AlertDialogHeader>
            <AlertDialogTitle>{removing?.name}を消しますか</AlertDialogTitle>
            <AlertDialogDescription>
              注文のある商品は削除不可（品切れにしてください）。
            </AlertDialogDescription>
          </AlertDialogHeader>
          <AlertDialogFooter>
            <AlertDialogCancel>やめる</AlertDialogCancel>
            <AlertDialogAction onClick={() => removing && void remove(removing)}>
              削除
            </AlertDialogAction>
          </AlertDialogFooter>
        </AlertDialogContent>
      </AlertDialog>
    </div>
  );
}
