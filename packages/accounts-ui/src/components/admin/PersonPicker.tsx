// 人を名前かメールで探して選ぶ（認証アプリの解除の対象）。検索は管理者だけ（API が確かめる）。
import { Button, Field, FieldDescription, FieldLabel, Input, Spinner } from '@kosensai/ui';
import { useState, type FormEvent } from 'react';
import { api, errorText } from '../../lib';
import type { PersonHit } from './types';

export function PersonPicker({
  value,
  disabled,
  onChange,
}: {
  value: PersonHit | null;
  disabled: boolean;
  onChange: (p: PersonHit | null) => void;
}) {
  const [q, setQ] = useState('');
  const [hits, setHits] = useState<PersonHit[] | null>(null);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<string | null>(null);

  async function handleSearch(ev: FormEvent) {
    ev.preventDefault();
    const term = q.trim();
    if (term.length < 2) {
      setError('2 文字以上で入力してください。');
      return;
    }
    setBusy(true);
    setError(null);
    try {
      const { data } = await api<PersonHit[]>(`/admin/people/search?q=${encodeURIComponent(term)}`);
      setHits(data);
    } catch (e) {
      setHits(null);
      setError(errorText(e, { 'invalid-query': '2 文字以上 100 文字までで入力してください。' }));
    } finally {
      setBusy(false);
    }
  }

  if (value) {
    return (
      <div className="flex flex-wrap items-center justify-between gap-3 rounded-lg border p-3">
        <div className="min-w-0">
          <p className="text-sm font-semibold">{value.name}</p>
          <p className="text-muted-foreground text-xs break-all">{value.email}</p>
        </div>
        <Button
          type="button"
          variant="outline"
          size="sm"
          disabled={disabled}
          onClick={() => onChange(null)}
        >
          選び直す
        </Button>
      </div>
    );
  }

  return (
    <div className="space-y-3">
      <form onSubmit={(e) => void handleSearch(e)} noValidate className="space-y-3">
        <Field>
          <FieldLabel htmlFor="person-q">名前かメール</FieldLabel>
          <Input
            id="person-q"
            value={q}
            maxLength={100}
            disabled={disabled || busy}
            onChange={(e) => setQ(e.target.value)}
            autoCapitalize="none"
            spellCheck={false}
          />
          <FieldDescription>2 文字以上。退会した人は出ません。</FieldDescription>
        </Field>
        <Button type="submit" variant="outline" disabled={disabled || busy}>
          {busy && <Spinner />}
          探す
        </Button>
      </form>
      {error && <p className="text-destructive text-sm">{error}</p>}
      {hits && hits.length === 0 && (
        <p className="text-muted-foreground text-sm">見つかりませんでした。</p>
      )}
      {hits && hits.length > 0 && (
        <ul className="divide-y rounded-lg border">
          {hits.map((h) => (
            <li
              key={h.id}
              className="flex flex-wrap items-center justify-between gap-3 px-3.5 py-3"
            >
              <div className="min-w-0">
                <p className="text-sm font-medium">{h.name}</p>
                <p className="text-muted-foreground text-xs break-all">{h.email}</p>
              </div>
              <Button type="button" size="sm" disabled={disabled} onClick={() => onChange(h)}>
                選ぶ
              </Button>
            </li>
          ))}
        </ul>
      )}
    </div>
  );
}
