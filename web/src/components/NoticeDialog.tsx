import { Link } from 'react-router';
import {
  Button,
  Dialog,
  DialogContent,
  DialogDescription,
  DialogHeader,
  DialogTitle,
} from '@kosensai/ui';
import { ExternalLink } from 'lucide-react';
import { AttachmentList } from '@/components/FilePreview';
import { Markdown } from '@/components/Markdown';
import { mdhm } from '@/lib/datetime';
import { inboxLink, type NoticeAttachment } from '@/lib/inbox';
import { TEXTS } from '@/lib/texts';

const T = TEXTS.notice;

export type NoticeContent = {
  title: string;
  body: string;
  link: string;
  /** 日時（送った時刻など）。なければ出さない */
  at?: string;
  attachments?: NoticeAttachment[];
};

/** お知らせの全文。本文（Markdown）・添付・「開く」（行き先があるとき）。受信箱と、送った記録で使う */
export function NoticeDialog({ notice, onClose }: { notice: NoticeContent; onClose: () => void }) {
  const link = inboxLink(notice.link);
  const attachments = notice.attachments ?? [];
  return (
    <Dialog open onOpenChange={(o) => !o && onClose()}>
      <DialogContent className="max-h-[90vh] overflow-y-auto">
        <DialogHeader>
          <DialogTitle className="break-words">{notice.title}</DialogTitle>
          {notice.at && <DialogDescription>{mdhm(notice.at)}</DialogDescription>}
        </DialogHeader>
        {notice.body.trim() !== '' ? (
          <Markdown text={notice.body} />
        ) : (
          attachments.length === 0 && <p className="text-muted-foreground text-sm">{T.noBody}</p>
        )}
        {attachments.length > 0 && (
          <section className="space-y-2">
            <h3 className="text-sm font-bold">{T.attachments}</h3>
            <AttachmentList attachments={attachments} />
          </section>
        )}
        {link && (
          <div>
            {link.kind === 'app' ? (
              <Button asChild variant="outline" className="h-11 sm:h-9">
                <Link to={link.href} onClick={onClose}>
                  <ExternalLink aria-hidden />
                  {T.open}
                </Link>
              </Button>
            ) : (
              <Button asChild variant="outline" className="h-11 sm:h-9">
                <a href={link.href} target="_blank" rel="noopener noreferrer">
                  <ExternalLink aria-hidden />
                  {T.open}
                </a>
              </Button>
            )}
          </div>
        )}
      </DialogContent>
    </Dialog>
  );
}
