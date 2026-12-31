import { useState, type FormEvent } from 'react';
import {
  Button,
  Field,
  FieldLabel,
  Input,
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
  Textarea,
  toast,
} from '@kosensai/ui';
import { messageFor } from '../api/messages';
import { sendNotice } from '../api/staff';
import { TEXTS } from '../lib/texts';

/** お知らせの送り先。全店舗は、店舗ごとに1通ずつ送る（API は店舗ごと） */
export const ALL_SHOPS = 'all';

export const NOTICE_TITLE_MAX = 60;
export const NOTICE_BODY_MAX = 500;

type Target = { id: string; name: string };

/**
 * 委員会からのお知らせ（21-FR-74）。送り先は全店舗か1店舗。API は店舗ごとなので、全店舗のときは店舗の数だけ送る。
 * 一部だけ失敗したら、失敗した店舗の名前を出し、本文は残す（もう一度送れるように）。
 */
export function NoticeForm({ shops }: { shops: Target[] }) {
  const [target, setTarget] = useState<string>(ALL_SHOPS);
  const [title, setTitle] = useState('');
  const [body, setBody] = useState('');
  const [sending, setSending] = useState(false);

  const titleOk = title.trim() !== '' && title.trim().length <= NOTICE_TITLE_MAX;
  const bodyOk = body.trim() !== '' && body.trim().length <= NOTICE_BODY_MAX;
  const targets = target === ALL_SHOPS ? shops : shops.filter((s) => s.id === target);
  const canSend = titleOk && bodyOk && targets.length > 0 && !sending;
  const targetLabel =
    target === ALL_SHOPS ? TEXTS.notice.allShops : (shops.find((s) => s.id === target)?.name ?? '');

  async function submit(e: FormEvent) {
    e.preventDefault();
    if (!canSend) return;
    setSending(true);
    const t = title.trim();
    const b = body.trim();
    const results = await Promise.allSettled(targets.map((s) => sendNotice(s.id, t, b)));
    setSending(false);
    const failed = targets.filter((_, i) => results[i]?.status === 'rejected');
    const failure = results.find((r): r is PromiseRejectedResult => r.status === 'rejected');
    if (failed.length === 0) {
      toast.success(
        target === ALL_SHOPS
          ? `${targets.length}店舗にお知らせを送りました`
          : `${targetLabel}にお知らせを送りました`,
      );
      setTitle('');
      setBody('');
      return;
    }
    toast.error(
      `${failed.map((s) => s.name).join('・')}への送信に失敗しました。${messageFor(failure?.reason)}`,
    );
  }

  return (
    <section aria-labelledby="notice-form" className="flex flex-col gap-3">
      <h2 id="notice-form" className="text-base font-semibold">
        お知らせを送る
      </h2>
      <p className="text-sm text-text-2">店舗担当の受信箱に届き、未読の印が出ます。</p>
      <form
        className="flex flex-col gap-3"
        onSubmit={(e) => void submit(e)}
        aria-label="お知らせの送信"
      >
        <Field className="w-full sm:w-72">
          <FieldLabel>{TEXTS.notice.recipientLabel}</FieldLabel>
          <Select value={target} onValueChange={(v) => v && setTarget(v)}>
            <SelectTrigger aria-label={TEXTS.notice.recipientLabel} className="w-full">
              <SelectValue />
            </SelectTrigger>
            <SelectContent>
              <SelectItem value={ALL_SHOPS}>{TEXTS.notice.allShops}</SelectItem>
              {shops.map((s) => (
                <SelectItem key={s.id} value={s.id}>
                  {s.name}
                </SelectItem>
              ))}
            </SelectContent>
          </Select>
        </Field>
        <Field className="w-full sm:w-96">
          <FieldLabel>{TEXTS.notice.titleLabel}</FieldLabel>
          <Input
            value={title}
            maxLength={NOTICE_TITLE_MAX}
            placeholder="例: 明日の集合時間について"
            onChange={(e) => setTitle(e.target.value)}
          />
        </Field>
        <Field className="w-full">
          <FieldLabel>{TEXTS.notice.bodyLabel}</FieldLabel>
          <Textarea
            value={body}
            maxLength={NOTICE_BODY_MAX}
            rows={4}
            onChange={(e) => setBody(e.target.value)}
          />
        </Field>
        <div>
          <Button type="submit" disabled={!canSend}>
            {sending ? '送信中…' : TEXTS.notice.sendTo(targetLabel)}
          </Button>
        </div>
      </form>
    </section>
  );
}
