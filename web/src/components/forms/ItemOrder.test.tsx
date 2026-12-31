// @vitest-environment jsdom
import { useState } from 'react';
import { render, screen } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { describe, expect, it } from 'vitest';
import { emptyItem, type EditorSection, type FormItem } from '@/lib/forms/items';
import { ItemOrder } from './ItemOrder';
import { TEXTS } from '@/lib/texts';

const sections: EditorSection[] = [
  { id: 's1', title: '団体', description: '' },
  { id: 's2', title: '調理', description: '' },
];
let current: FormItem[] = [];

function Harness({ init }: { init: FormItem[] }) {
  const [items, setItems] = useState(init);
  current = items;
  return <ItemOrder items={items} sections={sections} onChange={setItems} />;
}
const summary = () => current.map((i) => `${i.section}:${i.title}:${i.type}`);
const init = [
  { ...emptyItem('a', 'short'), title: '店名', section: 's1' },
  { ...emptyItem('b', 'short'), title: '手順', section: 's2' },
];

describe('項目の並べ替え', () => {
  it('項目名とセクションの見出しだけを出す', () => {
    render(<Harness init={init} />);
    expect(screen.getByRole('heading', { name: '団体' })).toBeTruthy();
    expect(screen.getByRole('button', { name: '店名' })).toBeTruthy();
    expect(screen.queryByLabelText('項目名')).toBeNull();
    expect(screen.queryByLabelText(TEXTS.common.required)).toBeNull();
  });

  it('行の間に項目を挿入し、そのまま名前を入れられる', async () => {
    const user = userEvent.setup();
    render(<Harness init={init} />);
    await user.click(screen.getByRole('button', { name: TEXTS.formFields.insertAfter('調理') }));
    await user.click(await screen.findByRole('menuitem', { name: '数値' }));
    expect(summary()).toEqual(['s1:店名:short', 's2::number', 's2:手順:short']);
    await user.type(screen.getByLabelText('項目名'), '席数{Enter}');
    expect(summary()).toEqual(['s1:店名:short', 's2:席数:number', 's2:手順:short']);
    expect(await screen.findByRole('button', { name: '席数' })).toBeTruthy();
  });
});
