import * as React from 'react';
import { cn, focusVisibleRing, disabledStyle } from '../lib/cn';

/**
 * 数字だけの一時的なコード（6桁の登録コードなど）の入力。1桁ずつの欄に分かれ、
 * 貼り付けで全部を一度に入れられる。見出しは label（画面の読み上げの名前）で必ず付ける。
 * autocomplete="one-time-code" で、端末の自動入力にも対応する（18-FR-52）。
 */
export function OtpInput({
  length = 6,
  value,
  onChange,
  onComplete,
  label,
  disabled = false,
  invalid = false,
  className,
}: {
  length?: number;
  value: string;
  onChange: (value: string) => void;
  onComplete?: (value: string) => void;
  /** 欄の名前（読み上げ）。例: 登録コード */
  label: string;
  disabled?: boolean;
  invalid?: boolean;
  className?: string;
}) {
  const refs = React.useRef<(HTMLInputElement | null)[]>([]);
  const digits = Array.from({ length }, (_, i) => value.charAt(i));

  const commit = (next: string) => {
    onChange(next);
    if (next.length === length) onComplete?.(next);
  };

  const focusAt = (i: number) => refs.current[Math.max(0, Math.min(length - 1, i))]?.focus();

  return (
    <div role="group" aria-label={label} className={cn('flex gap-2', className)}>
      {digits.map((digit, i) => (
        <input
          key={i}
          ref={(el) => {
            refs.current[i] = el;
          }}
          data-slot="otp-input"
          aria-label={`${label} ${i + 1}桁目`}
          autoComplete={i === 0 ? 'one-time-code' : 'off'}
          inputMode="numeric"
          pattern="[0-9]*"
          maxLength={1}
          disabled={disabled}
          aria-invalid={invalid || undefined}
          value={digit}
          onChange={(e) => {
            const typed = e.target.value.replace(/\D/g, '');
            if (typed === '') return;
            // 1桁ずつ入れる。途中の欄に入れたら、その位置に置いて次へ進む
            const chars = value.padEnd(length, ' ').split('');
            chars[i] = typed.charAt(typed.length - 1);
            const next = chars.join('').replace(/ /g, '').slice(0, length);
            commit(next);
            focusAt(Math.min(i + 1, length - 1));
          }}
          onPaste={(e) => {
            const pasted = e.clipboardData.getData('text').replace(/\D/g, '');
            if (pasted === '') return;
            e.preventDefault();
            commit(pasted.slice(0, length));
            focusAt(Math.min(pasted.length, length - 1));
          }}
          onKeyDown={(e) => {
            if (e.key === 'Backspace') {
              // 入力は左から詰めて入るので、Backspace は最後の1桁を消す
              e.preventDefault();
              if (value.length > 0) {
                onChange(value.slice(0, -1));
                focusAt(value.length - 1);
              }
            } else if (e.key === 'ArrowLeft') {
              focusAt(i - 1);
            } else if (e.key === 'ArrowRight') {
              focusAt(i + 1);
            }
          }}
          onFocus={(e) => e.target.select()}
          className={cn(
            'h-12 w-10 rounded-md border border-input bg-background text-center text-xl font-semibold tabular-nums shadow-xs sm:h-11 sm:w-11',
            'aria-invalid:border-destructive',
            focusVisibleRing,
            disabledStyle,
          )}
        />
      ))}
    </div>
  );
}
