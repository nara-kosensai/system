// @vitest-environment jsdom
import { describe, expect, it } from 'vitest';
import { render, screen } from '@testing-library/react';
import { Field, FieldDescription, FieldError, FieldLabel } from './field';
import { Input } from './input';

describe('Field', () => {
  it('見出しで入力欄に名前を付け、補足を説明として結ぶ', () => {
    render(
      <Field>
        <FieldLabel>メールアドレス</FieldLabel>
        <Input />
        <FieldDescription>大学のアドレスを入力</FieldDescription>
      </Field>,
    );
    const input = screen.getByRole('textbox', { name: 'メールアドレス' });
    expect(input).toHaveAccessibleDescription('大学のアドレスを入力');
    expect(input).not.toHaveAttribute('aria-invalid', 'true');
  });

  it('invalid のとき、エラーを表示し aria-invalid と aria-describedby で結ぶ', () => {
    render(
      <Field invalid>
        <FieldLabel>メールアドレス</FieldLabel>
        <Input defaultValue="taro" />
        <FieldDescription>大学のアドレスを入力</FieldDescription>
        <FieldError>形式が正しくありません</FieldError>
      </Field>,
    );
    const input = screen.getByRole('textbox', { name: 'メールアドレス' });
    expect(input).toHaveAttribute('aria-invalid', 'true');
    expect(input).toHaveAccessibleDescription(/形式が正しくありません/);
    expect(input).toHaveAccessibleDescription(/大学のアドレスを入力/);
    expect(screen.getByText('形式が正しくありません')).toHaveClass('text-text-assertive');
  });

  it('match で指定した検証（入力が空）を満たさないときは、エラーを表示しない', () => {
    render(
      <Field>
        <FieldLabel>名前</FieldLabel>
        <Input defaultValue="花子" />
        <FieldError match="valueMissing">名前を入力してください</FieldError>
      </Field>,
    );
    expect(screen.queryByText('名前を入力してください')).not.toBeInTheDocument();
  });
});
