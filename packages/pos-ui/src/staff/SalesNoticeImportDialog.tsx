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
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
  toast,
} from '@kosensai/ui';
import { importSalesNotice, listSalesNotices } from '../api/pos';
import { messageFor } from '../api/messages';
import { useLoad } from '../hooks/useLoad';
import { ErrorBlock, LoadingBlock } from './common';
import { TEXTS } from '../lib/texts';

type Notice = Awaited<ReturnType<typeof listSalesNotices>>[number];
type List = Notice['lists'][number];
type Key = List['keys'][number];

/**
 * 承認済みの販売届から商品と価格を取り込む（21-FR-76）。
 * 販売届・品目の配列・商品名と価格の項目は、届けの様式から一覧で選ぶ（ID や JSON は入力しない）。
 * 同じ名前の商品は飛ばし、飛ばした理由を結果に出す。
 */
export function SalesNoticeImportDialog({
  shopId,
  onClose,
  onImported,
}: {
  shopId: string;
  onClose: () => void;
  onImported: () => void;
}) {
  const notices = useLoad(() => listSalesNotices(shopId), `notices:${shopId}`);
  const [noticeId, setNoticeId] = useState('');
  const [listPath, setListPath] = useState('');
  const [nameKey, setNameKey] = useState('');
  const [priceKey, setPriceKey] = useState('');
  const [saving, setSaving] = useState(false);
  const [result, setResult] = useState<{
    created: number;
    skipped: { name: string; reason: string }[];
  } | null>(null);

  const notice = notices.data?.find((n) => n.requirementId === noticeId);
  const list = notice?.lists.find((l) => l.path === listPath);
  const textKeys: Key[] = list?.keys.filter((k) => k.kind === 'text') ?? [];
  const numberKeys: Key[] = list?.keys.filter((k) => k.kind === 'number') ?? [];
  const canSave =
    notice !== undefined && list !== undefined && nameKey !== '' && priceKey !== '' && !saving;

  function pickNotice(id: string) {
    setNoticeId(id);
    setListPath('');
    setNameKey('');
    setPriceKey('');
  }

  function pickList(path: string) {
    setListPath(path);
    setNameKey('');
    setPriceKey('');
  }

  async function save() {
    if (!notice || !list) return;
    setSaving(true);
    try {
      const res = await importSalesNotice(shopId, {
        requirementId: notice.requirementId,
        field: list.path,
        nameKey,
        priceKey,
      });
      setResult({ created: res.created.length, skipped: res.skipped });
      if (res.created.length > 0) onImported();
      toast.success(`${res.created.length}件の商品を取り込みました`);
    } catch (e) {
      toast.error(
        messageFor(
          e,
          '取り込めませんでした。店舗が参加に結びついているか、販売届が承認されているか確認してください',
        ),
      );
    } finally {
      setSaving(false);
    }
  }

  return (
    <Dialog open onOpenChange={(open) => !open && onClose()}>
      <DialogContent className="max-h-[90dvh] overflow-y-auto">
        <DialogTitle>販売届から取り込む</DialogTitle>
        <DialogDescription>
          承認済みの販売届の品目を商品として取り込みます。価格は届けの金額を使います。
        </DialogDescription>
        {notices.error !== undefined ? (
          <ErrorBlock
            error={notices.error}
            onRetry={notices.reload}
            title="販売届の読み込みに失敗しました"
          />
        ) : notices.data === undefined ? (
          <LoadingBlock label="読み込み中…" />
        ) : result !== null ? (
          <div className="flex flex-col gap-3">
            <p className="text-sm">{result.created}件を取り込みました。</p>
            {result.skipped.length > 0 && (
              <div className="flex flex-col gap-1 text-sm">
                <p className="font-medium">取り込まなかった品目</p>
                <ul className="list-disc pl-5">
                  {result.skipped.map((s, i) => (
                    <li key={`${s.name}-${i}`}>
                      {s.name || '（名前なし）'}: {s.reason}
                    </li>
                  ))}
                </ul>
              </div>
            )}
            <DialogFooter>
              <Button onClick={onClose}>閉じる</Button>
            </DialogFooter>
          </div>
        ) : notices.data.length === 0 ? (
          <p className="text-sm text-text-2">{TEXTS.salesImport.noNotices}</p>
        ) : (
          <form
            className="flex flex-col gap-3"
            onSubmit={(e) => {
              e.preventDefault();
              if (canSave) void save();
            }}
          >
            <Field>
              <FieldLabel>{TEXTS.salesImport.noticeLabel}</FieldLabel>
              <Select value={noticeId} onValueChange={(v) => v && pickNotice(v)}>
                <SelectTrigger aria-label={TEXTS.salesImport.noticeLabel} className="w-full">
                  <SelectValue placeholder="選ぶ" />
                </SelectTrigger>
                <SelectContent>
                  {notices.data.map((n) => (
                    <SelectItem key={n.requirementId} value={n.requirementId}>
                      {n.name}
                    </SelectItem>
                  ))}
                </SelectContent>
              </Select>
            </Field>
            {notice !== undefined && (
              <Field>
                <FieldLabel>品目の一覧</FieldLabel>
                <Select value={listPath} onValueChange={(v) => v && pickList(v)}>
                  <SelectTrigger aria-label="品目の一覧" className="w-full">
                    <SelectValue placeholder="選ぶ" />
                  </SelectTrigger>
                  <SelectContent>
                    {notice.lists.map((l) => (
                      <SelectItem key={l.path} value={l.path}>
                        {l.label}
                      </SelectItem>
                    ))}
                  </SelectContent>
                </Select>
              </Field>
            )}
            {list !== undefined && (
              <>
                <Field>
                  <FieldLabel>商品名の項目</FieldLabel>
                  <Select value={nameKey} onValueChange={(v) => v && setNameKey(v)}>
                    <SelectTrigger aria-label="商品名の項目" className="w-full">
                      <SelectValue placeholder="選ぶ" />
                    </SelectTrigger>
                    <SelectContent>
                      {textKeys.map((k) => (
                        <SelectItem key={k.key} value={k.key}>
                          {k.label}
                        </SelectItem>
                      ))}
                    </SelectContent>
                  </Select>
                </Field>
                <Field>
                  <FieldLabel>価格の項目（円）</FieldLabel>
                  <Select value={priceKey} onValueChange={(v) => v && setPriceKey(v)}>
                    <SelectTrigger aria-label="価格の項目" className="w-full">
                      <SelectValue placeholder="選ぶ" />
                    </SelectTrigger>
                    <SelectContent>
                      {numberKeys.map((k) => (
                        <SelectItem key={k.key} value={k.key}>
                          {k.label}
                        </SelectItem>
                      ))}
                    </SelectContent>
                  </Select>
                </Field>
              </>
            )}
            <DialogFooter>
              <Button type="button" variant="outline" onClick={onClose}>
                やめる
              </Button>
              <Button type="submit" disabled={!canSave}>
                {saving ? '取り込み中…' : '取り込む'}
              </Button>
            </DialogFooter>
          </form>
        )}
      </DialogContent>
    </Dialog>
  );
}
