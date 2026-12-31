import * as React from 'react';
import type { Meta, StoryObj } from '@storybook/react-vite';
import { Button } from './button';
import { Field, FieldDescription, FieldError, FieldLabel } from './field';
import { Input } from './input';
import { Textarea } from './textarea';

const meta = {
  title: 'Forms/Field',
  component: Field,
  tags: ['autodocs'],
} satisfies Meta<typeof Field>;

export default meta;
type Story = StoryObj<typeof meta>;

export const WithDescription: Story = {
  render: () => (
    <Field name="nickname" className="w-80">
      <FieldLabel>ニックネーム</FieldLabel>
      <Input placeholder="例: はなこ" />
      <FieldDescription>表示される名前です。本名でなくても構いません。</FieldDescription>
    </Field>
  ),
};

/** 送信時の検証でエラーを出す例。見出し・説明・エラーが入力欄と aria で結ばれる */
export const Invalid: Story = {
  render: () => (
    <form
      className="flex w-80 flex-col gap-5"
      onSubmit={(e) => {
        e.preventDefault();
      }}
    >
      <Field name="email" invalid>
        <FieldLabel>メールアドレス</FieldLabel>
        <Input type="email" defaultValue="taro.example" />
        <FieldError>メールアドレスの形式が正しくありません（例: name@example.ac.jp）</FieldError>
      </Field>
      <Field name="memo" invalid>
        <FieldLabel>連絡事項</FieldLabel>
        <Textarea rows={3} />
        <FieldError match="valueMissing">連絡事項を入力してください</FieldError>
      </Field>
      <Button type="submit" className="self-start">
        送信する
      </Button>
    </form>
  ),
};

export const RequiredWithSubmit: Story = {
  render: function RequiredStory() {
    const [message, setMessage] = React.useState('');
    return (
      <form
        className="flex w-80 flex-col gap-4"
        onSubmit={(e) => {
          e.preventDefault();
          setMessage('送信しました');
        }}
      >
        <Field name="name">
          <FieldLabel>氏名（必須）</FieldLabel>
          <Input required autoComplete="name" />
          <FieldError match="valueMissing">氏名を入力してください</FieldError>
        </Field>
        <Button type="submit">送信する</Button>
        <p aria-live="polite" className="text-sm text-text-success">
          {message}
        </p>
      </form>
    );
  },
};
