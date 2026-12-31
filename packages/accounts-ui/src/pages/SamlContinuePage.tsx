import { Alert, AlertDescription, Badge, Button, Radio, RadioGroup, Spinner } from '@kosensai/ui';
import { AlertTriangle, Info } from 'lucide-react';
import { useEffect, useState, type FormEvent } from 'react';
import { AuthLayout, StatusAlert, type StatusMessage } from '../components/AuthLayout';
import { api, errorText, queryParam, withStepUp } from '../lib';

const UUID = /^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$/i;

const KIND: Record<string, string> = { personal: '個人', teacher: '先生', shared: '共用' };
const REASON: Record<string, string> = {
  'account-disabled': 'この口座は現在使用不可です。',
  'no-identity': '接続先で使える ID がありません。',
  'not-approved': '接続先は未承認です。',
  'period-closed': '利用期間外です。',
};

interface SamlIdentity {
  id: string;
  displayName: string;
  kind: string;
  address: string;
  needsStepUp?: boolean;
}

interface PendingResponse {
  reason?: string;
  spName?: string;
  defaultIdentityId?: string;
  identities?: SamlIdentity[];
}

interface RespondData {
  acsUrl: string;
  samlResponse: string;
  relayState: string;
}

/** 応答を接続先の ACS へ、フォームで送る（HTTP-POST の結合） */
function sendToAcs(r: RespondData): void {
  const acs = new URL(r.acsUrl);
  if (acs.protocol !== 'https:' && acs.protocol !== 'http:') {
    throw new Error('bad-acs');
  }
  const f = document.createElement('form');
  f.method = 'post';
  f.action = acs.href;
  const samlInput = document.createElement('input');
  samlInput.type = 'hidden';
  samlInput.name = 'SAMLResponse';
  samlInput.value = r.samlResponse;
  const relayInput = document.createElement('input');
  relayInput.type = 'hidden';
  relayInput.name = 'RelayState';
  relayInput.value = r.relayState;
  f.append(samlInput, relayInput);
  document.body.append(f);
  f.submit();
}

export function SamlContinuePage() {
  const pendingId = queryParam('p') || '';
  const [step, setStep] = useState<'loading' | 'unavailable' | 'pick' | 'sending' | 'error'>(
    'loading',
  );
  const [status, setStatus] = useState<StatusMessage | null>(null);
  const [reason, setReason] = useState('');
  const [spName, setSpName] = useState('');
  const [identities, setIdentities] = useState<SamlIdentity[]>([]);
  const [selectedId, setSelectedId] = useState<string>('');
  const [busy, setBusy] = useState(false);

  useEffect(() => {
    let cancelled = false;
    async function load() {
      if (!UUID.test(pendingId)) throw new Error('bad-id');
      const { data } = await api<PendingResponse>(`/saml/pending/${pendingId}`);
      if (cancelled) return;
      if (data.reason) {
        setReason(REASON[data.reason] || 'この ID では続行不可です。');
        setStep('unavailable');
        return;
      }
      const list = data.identities ?? [];
      if (list.length === 0) {
        setStatus({ kind: 'error', text: '接続先で使える ID がありません。' });
        setStep('error');
        return;
      }
      setSpName(data.spName ?? '');
      setIdentities(list);
      setSelectedId(data.defaultIdentityId || list[0]?.id || '');
      setStep('pick');
    }
    load().catch(() => {
      if (cancelled) return;
      setStatus({
        kind: 'error',
        text: '画面を開けませんでした。接続先から再度ログインしてください。',
      });
      setStep('error');
    });
    return () => {
      cancelled = true;
    };
  }, [pendingId]);

  const chosen = identities.find((it) => it.id === selectedId);

  async function handleSubmit(ev: FormEvent) {
    ev.preventDefault();
    if (busy) return;
    if (!selectedId) {
      setStatus({ kind: 'error', text: 'ID を選んでください。' });
      return;
    }
    setBusy(true);
    setStatus(null);
    try {
      const { data } = await withStepUp(() =>
        api<RespondData>(`/saml/pending/${pendingId}/respond`, {
          method: 'POST',
          body: { identityId: selectedId },
        }),
      );
      setStep('sending');
      sendToAcs(data);
    } catch (e) {
      setStatus({
        kind: 'error',
        text: errorText(e, {
          'step-up-unavailable':
            'この ID の使用にはパスキーでの本人確認が必要です。パスキーがない場合は、ログインし直してください。',
          forbidden: 'この ID では続行不可です。',
        }),
      });
      setBusy(false);
    }
  }

  return (
    <AuthLayout title="ID の選択">
      <StatusAlert status={status} />

      {step === 'loading' && (
        <div className="text-muted-foreground flex items-center justify-center gap-2 py-4 text-sm">
          <Spinner />
          <span>読み込み中…</span>
        </div>
      )}

      {step === 'unavailable' && (
        <Alert variant="warning">
          <AlertTriangle aria-hidden />
          <AlertDescription>{reason}</AlertDescription>
        </Alert>
      )}

      {step === 'sending' && (
        <div className="text-muted-foreground flex items-center justify-center gap-2 py-4 text-sm">
          <Spinner />
          <span>接続先へ送信中…</span>
        </div>
      )}

      {step === 'pick' && (
        <form onSubmit={(e) => void handleSubmit(e)} noValidate className="space-y-4">
          <p className="text-sm">
            接続先: <strong className="font-semibold">{spName}</strong>
          </p>

          <fieldset className="space-y-2.5">
            <legend className="text-sm font-semibold">どの ID でログインしますか</legend>
            <RadioGroup
              value={selectedId}
              onValueChange={(v) => {
                if (typeof v === 'string') setSelectedId(v);
              }}
              className="gap-2"
            >
              {identities.map((it) => {
                const inputId = `identity-${it.id}`;
                return (
                  <label
                    key={it.id}
                    htmlFor={inputId}
                    className="hover:bg-accent/60 has-data-checked:border-primary has-data-checked:bg-accent/40 flex cursor-pointer items-start gap-3 rounded-lg border p-3 transition-colors"
                  >
                    <Radio id={inputId} value={it.id} className="mt-1" />
                    <div className="min-w-0 flex-1 space-y-0.5 text-sm">
                      <div className="flex flex-wrap items-center gap-2">
                        <span className="font-semibold">{it.displayName}</span>
                        <Badge variant="secondary">{KIND[it.kind] ?? 'ID'}</Badge>
                      </div>
                      <p className="text-muted-foreground font-mono text-xs break-all">
                        {it.address}
                      </p>
                    </div>
                  </label>
                );
              })}
            </RadioGroup>
          </fieldset>

          {chosen?.needsStepUp && (
            <Alert variant="info">
              <Info aria-hidden />
              <AlertDescription>
                この ID の使用にはパスキーでの本人確認が必要です。
              </AlertDescription>
            </Alert>
          )}

          <Button type="submit" className="w-full" disabled={busy}>
            {busy && <Spinner />}
            この ID で続行
          </Button>
        </form>
      )}
    </AuthLayout>
  );
}
