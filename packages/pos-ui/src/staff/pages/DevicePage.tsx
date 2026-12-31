import { useState } from 'react';
import {
  Button,
  Field,
  FieldDescription,
  FieldLabel,
  Alert,
  AlertDescription,
  OtpInput,
} from '@kosensai/ui';
import { pairDevice } from '../../api/pos';
import { messageFor } from '../../api/messages';
import { purposeHome, useDevice } from '../device';
import { Navigate } from 'react-router';

/**
 * 共用端末の登録（21-FR-03）。店長が出した6桁のコードを入れると、端末に用途の Cookie が付き、用途の画面へ進む。
 * ログインは要らない。登録のあとは全画面で開き直す（端末の殻を読み直すため）。
 */
export function DevicePage() {
  const device = useDevice();
  const [code, setCode] = useState('');
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<unknown>(null);

  if (device) return <Navigate to={purposeHome(device)} replace />;

  async function submit(value: string) {
    if (value.length !== 6 || busy) return;
    setBusy(true);
    setError(null);
    try {
      const self = await pairDevice(value);
      // 端末の殻は起動時に Cookie を確かめるので、読み直して用途の画面へ
      window.location.assign(purposeHome(self));
    } catch (e) {
      setError(e);
      setCode('');
    } finally {
      setBusy(false);
    }
  }

  return (
    <div className="mx-auto flex max-w-md flex-col gap-6 p-6">
      <header>
        <h1 className="text-xl font-semibold">共用端末の登録</h1>
        <p className="mt-1 text-sm text-text-2">
          店長の画面の6桁の登録コードを入力してください（10分間に1回だけ使えます）。
        </p>
      </header>
      <form
        className="flex flex-col gap-4"
        onSubmit={(e) => {
          e.preventDefault();
          void submit(code);
        }}
      >
        <Field>
          <FieldLabel>登録コード</FieldLabel>
          <OtpInput
            label="登録コード"
            value={code}
            onChange={setCode}
            onComplete={(v) => void submit(v)}
            invalid={error !== null}
            disabled={busy}
          />
          <FieldDescription>数字6桁。貼り付けもできます。</FieldDescription>
        </Field>
        {error !== null && (
          <Alert variant="destructive" role="alert">
            <AlertDescription>
              {messageFor(error, 'コードが違うか期限切れです。店長に再発行してもらってください')}
            </AlertDescription>
          </Alert>
        )}
        <Button type="submit" size="lg" disabled={busy || code.length !== 6}>
          {busy ? '登録中…' : '登録'}
        </Button>
      </form>
    </div>
  );
}
