import { useState } from 'react';
import { Link, useLoaderData } from 'react-router';
import { CheckCircle2, Copy, FileText, Paperclip } from 'lucide-react';
import { Button, Card, Tabs, TabsContent, TabsList, TabsTrigger } from '@kosensai/ui';
import { Page, PageHeader } from '@/components/Page';
import { TEXTS } from '@/lib/texts';

/** 画面の loader が、AI アプリに登録する URL（管理の画面と同じ値）を渡す。取れないときは null */
export type AccountingMcpData = { serverUrl: string | null };

const T = TEXTS.accountingMcp;

/** 流れの 3 段。絵はアイコンで示す */
const STEPS = [
  { icon: Paperclip, title: T.step1Title, text: T.step1Text },
  { icon: FileText, title: T.step2Title, text: T.step2Text },
  { icon: CheckCircle2, title: T.step3Title, text: T.step3Text },
];

function CopyBox({ label, value }: { label: string; value: string }) {
  const [copied, setCopied] = useState(false);
  const copy = async () => {
    await navigator.clipboard.writeText(value);
    setCopied(true);
  };
  return (
    <div className="flex flex-col gap-2 sm:flex-row sm:items-center">
      <code className="bg-muted min-w-0 flex-1 rounded-md px-3 py-2 text-sm break-all">
        {value}
      </code>
      <Button variant="outline" onClick={() => void copy()} aria-label={label}>
        <Copy className="size-4" aria-hidden />
        {copied ? T.copied : T.copy}
      </Button>
    </div>
  );
}

function Steps({ items }: { items: string[] }) {
  return (
    <ol className="list-decimal space-y-2 pl-5 text-sm">
      {items.map((t) => (
        <li key={t}>{t}</li>
      ))}
    </ol>
  );
}

/** AI アプリごとの手順。Gemini は Gemini CLI で使う */
export function AccountingMcp() {
  const { serverUrl } = useLoaderData<AccountingMcpData>();
  if (!serverUrl) {
    return (
      <Page width="mid">
        <PageHeader title={T.pageTitle} />
        <div className="space-y-2 text-sm">
          <p>{T.noAccess}</p>
          <p className="text-muted-foreground">{T.noAccessHint}</p>
        </div>
      </Page>
    );
  }
  const url = serverUrl;
  return (
    <Page width="mid">
      <p className="text-muted-foreground text-sm">{T.pageTitle}</p>
      <section className="mb-8 space-y-3">
        <h1 className="text-2xl font-semibold text-balance">{T.headline}</h1>
        <p className="text-muted-foreground text-sm">{T.introDraft}</p>
        <p className="text-muted-foreground text-sm">{T.introWho}</p>
      </section>

      <section className="mb-8 grid gap-3 sm:grid-cols-3" aria-label={T.stepsLabel}>
        {STEPS.map((s, i) => (
          <Card key={s.title} className="flex flex-col gap-2 p-4">
            <span className="bg-primary/10 text-primary flex size-10 items-center justify-center rounded-full">
              <s.icon className="size-5" aria-hidden />
            </span>
            <p className="text-sm font-medium">
              {i + 1}. {s.title}
            </p>
            <p className="text-muted-foreground text-xs">{s.text}</p>
          </Card>
        ))}
      </section>

      <section className="mb-8 space-y-2">
        <h2 className="text-base font-semibold">{T.promptTitle}</h2>
        <CopyBox label={T.promptCopy} value={T.promptExample} />
      </section>

      <section className="mb-8 space-y-2">
        <h2 className="text-base font-semibold">{T.urlTitle}</h2>
        <p className="text-muted-foreground text-xs">{T.urlHint}</p>
        <CopyBox label={T.urlCopy} value={url} />
      </section>

      <section className="space-y-3">
        <h2 className="text-base font-semibold">{T.howTitle}</h2>
        <Tabs defaultValue="claude">
          <TabsList className="h-auto flex-wrap">
            <TabsTrigger value="claude">Claude</TabsTrigger>
            <TabsTrigger value="chatgpt">ChatGPT</TabsTrigger>
            <TabsTrigger value="gemini-cli">Gemini CLI</TabsTrigger>
          </TabsList>

          <TabsContent value="gemini-cli" className="pt-4">
            <Steps items={[T.geminiCliStep1, T.geminiCliStep2]} />
            <p className="text-muted-foreground mt-2 text-xs">{T.pdfGeminiCli}</p>
            <div className="mt-3">
              <CopyBox
                label={T.geminiCliCommandCopy}
                value={`gemini mcp add --transport http kos ${url}`}
              />
            </div>
            <p className="text-muted-foreground mt-2 text-xs">{T.geminiCliNoBrowser}</p>
          </TabsContent>

          <TabsContent value="claude" className="pt-4">
            <Steps items={[T.claudeStep1, T.claudeStep2, T.claudeStep3, T.claudeStep4]} />
            <p className="text-muted-foreground mt-3 text-xs">{T.pdfClaude}</p>
            <p className="text-muted-foreground mt-3 text-xs">{T.claudeNote}</p>
          </TabsContent>

          <TabsContent value="chatgpt" className="pt-4">
            <Steps items={[T.chatgptStep1, T.chatgptStep2, T.chatgptStep3]} />
            <p className="text-muted-foreground mt-3 text-xs">{T.pdfChatGPT}</p>
            <p className="text-muted-foreground mt-3 text-xs">{T.chatgptNote}</p>
          </TabsContent>
        </Tabs>
      </section>

      <p className="text-muted-foreground mt-6 text-xs">{T.footerSame}</p>
      <div className="mt-4">
        <Button variant="outline" asChild>
          <Link to="/accounting/receipts">{T.backToList}</Link>
        </Button>
      </div>
    </Page>
  );
}
