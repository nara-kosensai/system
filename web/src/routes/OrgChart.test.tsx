// @vitest-environment jsdom
import { fireEvent, screen, waitFor, within } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { beforeEach, describe, expect, it, vi } from 'vitest';
import { renderRoute } from '../test/renderRoute';
import { OrgChart, type OrgChartData } from './OrgChart';

vi.mock('../api', async (orig) => ({
  ...(await orig<typeof import('../api')>()),
  orgApi: {
    setLeadership: vi.fn(() => Promise.resolve({ representativeId: null, deputyIds: [] })),
  },
}));
import { orgApi } from '../api';
import { TEXTS } from '@/lib/texts';

const member = (
  id: number,
  name: string,
  alsoIn: string[] = [],
  position: string | null = null,
) => ({
  id,
  name,
  alsoIn,
  position,
});
const chart: OrgChartData['chart'] = {
  representative: null,
  deputies: [],
  directReports: [],
  departments: [
    {
      id: 1,
      name: '総務部',
      managers: [member(1, '総務部長')],
      members: [member(2, '山田'), member(3, '鈴木', ['模擬店部'])],
    },
    { id: 2, name: '模擬店部', managers: [], members: [member(3, '鈴木', ['総務部'])] },
  ],
  unassigned: [member(9, '無所属さん')],
  totals: { people: 4, managers: 1, general: 2 },
};
const candidates = [
  { id: 1, name: '総務部長' },
  { id: 2, name: '山田' },
  { id: 3, name: '鈴木' },
];
const show = (
  loaderData: OrgChartData = { chart, canEdit: true, candidates },
  path = '/staff/org?view=cards',
) =>
  // 編集できる人の表示は、編集を開いた状態（?edit=1）で確かめる
  renderRoute(loaderData.canEdit ? `${path}${path.includes('?') ? '&' : '?'}edit=1` : path, {
    path: '/staff/org',
    element: <OrgChart />,
    loaderData,
  });

describe('組織図（カード表示）', () => {
  it('部門ごとに、幹部と一般役職を分けて表示する', async () => {
    show();
    const general = within(
      await screen.findByRole('region', { name: TEXTS.orgChart.generalOf('総務部') }),
    );
    const managers = within(
      screen.getByRole('region', { name: TEXTS.orgChart.managersOf('総務部') }),
    );
    expect(managers.getByText('総務部長')).toBeTruthy();
    expect(managers.queryByText('山田')).toBeNull();
    expect(general.getByText('山田')).toBeTruthy();
    expect(general.queryByText('総務部長')).toBeNull();
  });

  it('いない区分は、空だと分かるように表示する', async () => {
    show();
    const managers = within(
      await screen.findByRole('region', { name: TEXTS.orgChart.managersOf('模擬店部') }),
    );
    expect(managers.getByText(TEXTS.orgChart.noExecutive)).toBeTruthy();
  });

  it('兼務先と、部門未所属の人も分かる', async () => {
    show();
    const general = within(
      await screen.findByRole('region', { name: TEXTS.orgChart.generalOf('総務部') }),
    );
    expect(general.getByText(TEXTS.orgChart.alsoIn('模擬店部'))).toBeTruthy();
    expect(screen.getByText(TEXTS.orgChart.groupCount(TEXTS.orgChart.unassigned, 1))).toBeTruthy();
    expect(screen.getByText('無所属さん')).toBeTruthy();
  });

  it('人数の内訳を出す', async () => {
    show();
    await screen.findByText(TEXTS.common.everyone);
    const count = (label: string) =>
      screen.getAllByText(label).find((e) => e.tagName === 'DT')?.nextSibling?.textContent;
    expect(count('一般役職')).toBe('2');
    expect(count('幹部')).toBe('1');
  });

  it('名前からユーザーの詳細へ移れる', async () => {
    show();
    const link = within(
      await screen.findByRole('region', { name: TEXTS.orgChart.managersOf('総務部') }),
    ).getByRole('link', { name: '総務部長' });
    expect(link.getAttribute('href')).toBe('/admin/people/1');
  });

  it('管理者でない人には、ユーザー管理へのリンクも編集の案内も出さない', async () => {
    show({ chart, canEdit: false, candidates: [] });
    const managers = within(
      await screen.findByRole('region', { name: TEXTS.orgChart.managersOf('総務部') }),
    );
    expect(managers.getByText('総務部長')).toBeTruthy();
    expect(managers.queryByRole('link')).toBeNull();
    expect(screen.queryByText(/「ユーザー」の編集で変えられます/)).toBeNull();
  });

  it('部門も人もいなくても壊れない', async () => {
    show({
      chart: {
        representative: null,
        deputies: [],
        directReports: [],
        departments: [],
        unassigned: [],
        totals: { people: 0, managers: 0, general: 0 },
      },
      canEdit: false,
      candidates: [],
    });
    expect(await screen.findByText(TEXTS.orgChart.noDepartment)).toBeTruthy();
  });
});

describe('組織図（横向きの階層図）', () => {
  const tree = () => show({ chart, canEdit: false, candidates: [] }, '/staff/org');
  const node = (text: string) => screen.getByText(text).closest('li')!;

  it('開いたときは階層図になる', async () => {
    tree();
    expect(await screen.findByRole('region', { name: TEXTS.orgChart.title })).toBeTruthy();
    expect(screen.queryByRole('region', { name: TEXTS.orgChart.managersOf('総務部') })).toBeNull();
  });

  it('運営の先に部門のブロックが並び、所属者はそのブロックの中に入る', async () => {
    tree();
    await screen.findByRole('region', { name: TEXTS.orgChart.title });
    const root = node('高専祭実行委員会');
    const dept = node('総務部');
    expect(root.contains(dept)).toBe(true);
    // 所属者は部門のブロックの中。人ごとの枝は出さない（部門の先に、さらに枝は伸びない）
    expect(within(dept).getByText('総務部長')).toBeTruthy();
    expect(within(dept).getByText('山田')).toBeTruthy();
    expect(within(dept).getByText('鈴木')).toBeTruthy();
    expect(dept.querySelector('ul > li ul > li > ul')).toBeNull();
    // ほかの部門の人は入らない
    expect(within(dept).queryByText('学生A（Buddycomあり）')).toBeNull();
  });

  it('ブロックの中で、幹部と一般役職を分ける', async () => {
    tree();
    await screen.findByRole('region', { name: TEXTS.orgChart.title });
    const dept = within(node('総務部'));
    const managers = dept.getByText(TEXTS.orgChart.managersCount(1)).closest('div')!;
    const general = dept.getByText(TEXTS.orgChart.generalCount(2)).closest('div')!;
    expect(managers).not.toBe(general);
    expect(within(managers).getByText('総務部長')).toBeTruthy();
    expect(within(managers).queryByText('山田')).toBeNull();
    expect(within(general).getByText('山田')).toBeTruthy();
    expect(within(general).queryByText('総務部長')).toBeNull();
    expect(dept.getByText('3人')).toBeTruthy();
  });

  it('いない区分は出さず、部門未所属の人も1つのブロックにまとめる', async () => {
    tree();
    await screen.findByRole('region', { name: TEXTS.orgChart.title });
    const dept = within(node('模擬店部'));
    expect(dept.queryByText(/幹部（/)).toBeNull();
    expect(dept.getByText(TEXTS.orgChart.generalCount(1))).toBeTruthy();
    expect(within(node(TEXTS.orgChart.unassigned)).getByText('無所属さん')).toBeTruthy();
  });

  it('だれもいない部門のブロックは、空だと分かる', async () => {
    show(
      {
        chart: {
          representative: null,
          deputies: [],
          directReports: [],
          departments: [{ id: 1, name: '企画部', managers: [], members: [] }],
          unassigned: [],
          totals: { people: 0, managers: 0, general: 0 },
        },
        canEdit: false,
        candidates: [],
      },
      '/staff/org',
    );
    await screen.findByRole('region', { name: TEXTS.orgChart.title });
    expect(within(node('企画部')).getByText(TEXTS.orgChart.noMembers)).toBeTruthy();
  });

  it('兼務先も、所属者の横に出る', async () => {
    tree();
    await screen.findByRole('region', { name: TEXTS.orgChart.title });
    const dept = within(node('総務部'));
    expect(dept.getByText(TEXTS.orgChart.alsoIn('模擬店部'))).toBeTruthy();
  });

  it('管理者なら、人の名前からユーザーの詳細へ移れる', async () => {
    show({ chart, canEdit: true, candidates }, '/staff/org');
    const link = await screen.findByRole('link', { name: '山田' });
    expect(link.getAttribute('href')).toBe('/admin/people/2');
  });

  it('タブでカード表示に切り替えられ、また戻れる', async () => {
    tree();
    await userEvent.click(
      await screen.findByRole('tab', { name: TEXTS.orgChart.cardPerDepartment }),
    );
    expect(
      await screen.findByRole('region', { name: TEXTS.orgChart.managersOf('総務部') }),
    ).toBeTruthy();
    expect(screen.queryByRole('region', { name: TEXTS.orgChart.title })).toBeNull();
    await userEvent.click(screen.getByRole('tab', { name: TEXTS.orgChart.horizontalChart }));
    expect(await screen.findByRole('region', { name: TEXTS.orgChart.title })).toBeTruthy();
  });

  it('部門がなくても、所属のない人は階層図に出る', async () => {
    show(
      {
        chart: {
          representative: null,
          deputies: [],
          directReports: [],
          departments: [],
          unassigned: [member(9, '無所属さん')],
          totals: { people: 1, managers: 0, general: 0 },
        },
        canEdit: false,
        candidates: [],
      },
      '/staff/org',
    );
    expect(await screen.findByText('無所属さん')).toBeTruthy();
  });
});

describe('組織の代表者', () => {
  beforeEach(() => vi.clearAllMocks());
  const withRep = { ...chart, representative: member(2, '山田代表') };

  it('階層図の最上位に代表者が載る', async () => {
    show({ chart: withRep, canEdit: false, candidates: [] }, '/staff/org');
    await screen.findByRole('region', { name: TEXTS.orgChart.title });
    const root = within(screen.getByText('高専祭実行委員会').closest('li')!);
    expect(root.getByText('代表者')).toBeTruthy();
    expect(root.getByText('山田代表')).toBeTruthy();
  });

  it('カード表示でも、最上位に代表者が載る', async () => {
    show({ chart: withRep, canEdit: false, candidates: [] }, '/staff/org?view=cards');
    expect(await screen.findByText('山田代表')).toBeTruthy();
    expect(screen.getByText('代表者')).toBeTruthy();
  });

  it('未設定なら、そう表示する', async () => {
    show({ chart, canEdit: false, candidates: [] }, '/staff/org');
    expect(await screen.findByText(TEXTS.common.unset)).toBeTruthy();
  });

  it('管理者でない人には、設定欄を出さない', async () => {
    show({ chart: withRep, canEdit: false, candidates: [] }, '/staff/org');
    await screen.findByRole('region', { name: TEXTS.orgChart.title });
    expect(screen.queryByRole('combobox', { name: '代表者' })).toBeNull();
  });

  const choose = async (name: string) => {
    const trigger = await screen.findByRole('combobox', { name: '代表者' });
    await userEvent.click(trigger);
    await userEvent.click(await screen.findByRole('option', { name }));
  };

  it('管理者は、選ぶとすぐ代表者に設定できる', async () => {
    show({ chart, canEdit: true, candidates }, '/staff/org');
    await choose('鈴木');
    await waitFor(() => expect(orgApi.setLeadership).toHaveBeenCalledWith(3, [], []));
  });

  it('管理者は「設定しない」で代表者を外せる', async () => {
    show({ chart: withRep, canEdit: true, candidates }, '/staff/org');
    await choose(TEXTS.common.unset);
    await waitFor(() => expect(orgApi.setLeadership).toHaveBeenCalledWith(null, [], []));
  });

  it('設定に失敗したら、その場にエラーを出す', async () => {
    vi.mocked(orgApi.setLeadership).mockRejectedValueOnce(new Error('失敗しました'));
    show({ chart, canEdit: true, candidates }, '/staff/org');
    await choose('山田');
    expect(await screen.findByText('失敗しました')).toBeTruthy();
  });
});

describe('副代表者', () => {
  beforeEach(() => vi.clearAllMocks());
  const lead = {
    ...chart,
    representative: member(1, '総務部長'),
    deputies: [member(2, '山田'), member(3, '鈴木')],
  };
  const showLead = (over: Partial<OrgChartData> = {}, path = '/staff/org') =>
    show({ chart: lead, canEdit: false, candidates: [], ...over }, path);

  it('階層図では、代表者の下に副代表者、その下に部門が並ぶ', async () => {
    showLead();
    await screen.findByRole('region', { name: TEXTS.orgChart.title });
    const root = screen.getByText('高専祭実行委員会').closest('li')!;
    const deputy = within(root)
      .getByText(TEXTS.orgChart.groupCount(TEXTS.orgChart.deputies, 2))
      .closest('li')!;
    expect(root.contains(deputy)).toBe(true);
    // 副代表者のブロック（見出しの親）の中に、2人が入る
    const block = within(
      within(deputy)
        .getByText(TEXTS.orgChart.groupCount(TEXTS.orgChart.deputies, 2))
        .closest('div')!.parentElement!,
    );
    expect(block.getByText('山田')).toBeTruthy();
    expect(block.getByText('鈴木')).toBeTruthy();
    // 部門は、副代表者の下
    const dept = within(deputy).getByText('総務部').closest('li')!;
    expect(deputy.contains(dept)).toBe(true);
  });

  it('副代表者がいなければ、代表者の下に部門が直接並ぶ', async () => {
    show({ chart: { ...lead, deputies: [] }, canEdit: false, candidates: [] }, '/staff/org');
    await screen.findByRole('region', { name: TEXTS.orgChart.title });
    expect(screen.queryByText(/副代表者（/)).toBeNull();
    const root = screen.getByText('高専祭実行委員会').closest('li')!;
    expect(within(root).getByText('総務部')).toBeTruthy();
  });

  it('カード表示でも、代表者と部門の間に副代表者が載る', async () => {
    showLead({}, '/staff/org?view=cards');
    const block = within(
      (await screen.findByText(TEXTS.orgChart.groupCount(TEXTS.orgChart.deputies, 2))).closest(
        'div',
      )!.parentElement!,
    );
    expect(block.getByText('山田')).toBeTruthy();
    expect(block.getByText('鈴木')).toBeTruthy();
  });

  describe('管理者の設定欄', () => {
    const pick = async (label: string, option: string) => {
      const trigger = await screen.findByRole('combobox', { name: label });
      await userEvent.click(trigger);
      await userEvent.click(await screen.findByRole('option', { name: option }));
    };

    it('一般ユーザーには出ない', async () => {
      showLead();
      await screen.findByRole('region', { name: TEXTS.orgChart.title });
      expect(screen.queryByRole('combobox', { name: TEXTS.orgChart.addDeputy })).toBeNull();
      expect(screen.queryByRole('button', { name: /副代表者から外す/ })).toBeNull();
    });

    it('選んだ人を、いまの副代表者に足して保存する', async () => {
      showLead({ canEdit: true, candidates: [...candidates, { id: 4, name: '佐藤' }] });
      await pick(TEXTS.orgChart.addDeputy, '佐藤');
      await waitFor(() => expect(orgApi.setLeadership).toHaveBeenCalledWith(1, [2, 3, 4], []));
    });

    it('候補に、代表者と、すでに副代表者の人は出ない', async () => {
      showLead({ canEdit: true, candidates: [...candidates, { id: 4, name: '佐藤' }] });
      await userEvent.click(
        await screen.findByRole('combobox', { name: TEXTS.orgChart.addDeputy }),
      );
      const names = (await screen.findAllByRole('option')).map((o) => o.textContent);
      expect(names).toEqual(['佐藤']);
    });

    it('✕で、その人だけを副代表者から外す', async () => {
      showLead({ canEdit: true, candidates });
      fireEvent.click(
        await screen.findByRole('button', { name: TEXTS.orgChart.removeDeputy('山田') }),
      );
      await waitFor(() => expect(orgApi.setLeadership).toHaveBeenCalledWith(1, [3], []));
    });

    it('代表者を外すと、副代表者も外れる', async () => {
      showLead({ canEdit: true, candidates });
      await pick('代表者', TEXTS.common.unset);
      await waitFor(() => expect(orgApi.setLeadership).toHaveBeenCalledWith(null, [], []));
    });

    it('副代表者だった人を代表者にすると、副代表者からは外れる', async () => {
      showLead({ canEdit: true, candidates });
      await pick('代表者', '山田');
      await waitFor(() => expect(orgApi.setLeadership).toHaveBeenCalledWith(2, [3], []));
    });

    it('代表者がいないと、副代表者は追加できない', async () => {
      show(
        { chart: { ...chart, representative: null, deputies: [] }, canEdit: true, candidates },
        '/staff/org',
      );
      const add = await screen.findByRole('combobox', { name: TEXTS.orgChart.addDeputy });
      expect(add.hasAttribute('disabled')).toBe(true);
    });
  });
});

describe('代表者の直属', () => {
  beforeEach(() => vi.clearAllMocks());
  const lead = {
    ...chart,
    representative: member(1, '総務部長'),
    deputies: [member(2, '山田')],
    directReports: [member(3, '鈴木', [], '会計')],
  };
  const pick = async (label: string, option: string) => {
    const trigger = await screen.findByRole('combobox', { name: label });
    await userEvent.click(trigger);
    await userEvent.click(await screen.findByRole('option', { name: option }));
  };

  it('階層図では、代表者のすぐ下に、副代表者とは別の枝で載る', async () => {
    show({ chart: lead, canEdit: false, candidates: [] }, '/staff/org');
    await screen.findByRole('region', { name: TEXTS.orgChart.title });
    const root = screen.getByText('高専祭実行委員会').closest('li')!;
    const direct = within(root)
      .getByText(TEXTS.orgChart.groupCount(TEXTS.orgChart.directReports, 1))
      .closest('li')!;
    expect(root.contains(direct)).toBe(true);
    expect(within(direct).getByText('鈴木')).toBeTruthy();
    expect(within(direct).getByText('会計')).toBeTruthy();
    // 部門は直属の下には入らない
    expect(within(direct).queryByText('総務部')).toBeNull();
  });

  it('カード表示でも載る', async () => {
    show({ chart: lead, canEdit: false, candidates: [] }, '/staff/org?view=cards');
    const block = within(
      (await screen.findByText(TEXTS.orgChart.groupCount(TEXTS.orgChart.directReports, 1))).closest(
        'div',
      )!.parentElement!,
    );
    expect(block.getByText('鈴木')).toBeTruthy();
  });

  it('役目を入れて選ぶと、いまの直属に足して保存する', async () => {
    show(
      { chart: lead, canEdit: true, candidates: [...candidates, { id: 4, name: '佐藤' }] },
      '/staff/org',
    );
    fireEvent.change(await screen.findByRole('textbox', { name: TEXTS.orgChart.directRole }), {
      target: { value: ' 書記 ' },
    });
    await pick(TEXTS.orgChart.addDirect, '佐藤');
    await waitFor(() =>
      expect(orgApi.setLeadership).toHaveBeenCalledWith(
        1,
        [2],
        [
          { userId: 3, title: '会計' },
          { userId: 4, title: '書記' },
        ],
      ),
    );
  });

  it('候補に、代表者・副代表者・すでに直属の人は出ない', async () => {
    show(
      { chart: lead, canEdit: true, candidates: [...candidates, { id: 4, name: '佐藤' }] },
      '/staff/org',
    );
    await userEvent.click(await screen.findByRole('combobox', { name: TEXTS.orgChart.addDirect }));
    const names = (await screen.findAllByRole('option')).map((o) => o.textContent);
    expect(names).toEqual(['佐藤']);
  });

  it('✕で、その人だけを直属から外す', async () => {
    show({ chart: lead, canEdit: true, candidates }, '/staff/org');
    fireEvent.click(
      await screen.findByRole('button', { name: TEXTS.orgChart.removeDirect('鈴木') }),
    );
    await waitFor(() => expect(orgApi.setLeadership).toHaveBeenCalledWith(1, [2], []));
  });

  it('代表者を外すと、直属も外れる', async () => {
    show({ chart: lead, canEdit: true, candidates }, '/staff/org');
    await pick('代表者', TEXTS.common.unset);
    await waitFor(() => expect(orgApi.setLeadership).toHaveBeenCalledWith(null, [], []));
  });

  it('直属だった人を代表者にすると、直属からは外れる', async () => {
    show({ chart: lead, canEdit: true, candidates }, '/staff/org');
    await pick('代表者', '鈴木');
    await waitFor(() => expect(orgApi.setLeadership).toHaveBeenCalledWith(3, [2], []));
  });
});

describe('幹部のポジション', () => {
  const withPosition = {
    ...chart,
    departments: [
      {
        id: 1,
        name: '総務部',
        managers: [member(1, '総務部長', [], '部長'), member(5, '補佐', [], null)],
        members: [member(2, '山田')],
      },
    ],
  };

  it('階層図でも、カード表示でも、幹部の名前の横にポジションが出る', async () => {
    for (const path of ['/staff/org', '/staff/org?view=cards']) {
      const { unmount } = show({ chart: withPosition, canEdit: false, candidates: [] }, path);
      const dept = within((await screen.findByText('総務部長')).closest('li')!);
      expect(dept.getByText('部長')).toBeTruthy();
      unmount();
    }
  });

  it('ポジションのない人には、何も付けない', async () => {
    show({ chart: withPosition, canEdit: false, candidates: [] }, '/staff/org');
    const row = (await screen.findByText('補佐')).closest('li')!;
    expect(within(row).queryByText('部長')).toBeNull();
    expect(row.querySelectorAll('[data-slot=badge]')).toHaveLength(0);
  });
});

describe('組織図（課・班）', () => {
  const withUnits: OrgChartData = {
    chart: {
      ...chart,
      departments: [
        {
          ...chart.departments[0]!,
          units: [
            { id: 10, name: '会計課', managers: [], members: [member(5, '経理さん')] },
            { id: 11, name: '庶務班', managers: [], members: [] },
          ],
        },
      ],
    },
    canEdit: false,
    candidates: [],
  };

  it('カード表示では、部門の中に課・班ごとの所属者を出し、部門の人数に含める', async () => {
    show(withUnits, '/staff/org?view=cards');
    const unit = await screen.findByRole('region', { name: '総務部の会計課' });
    expect(within(unit).getByText('経理さん')).toBeTruthy();
    expect(screen.getByRole('region', { name: '総務部の庶務班' })).toBeTruthy();
    expect(screen.getByText('4人')).toBeTruthy(); // 部長・山田・鈴木 + 経理さん
  });

  it('階層図では、課・班が部門の下の枝になる', async () => {
    show(withUnits, '/staff/org');
    const tree = await screen.findByRole('region', { name: TEXTS.orgChart.title });
    expect(within(tree).getByText('会計課')).toBeTruthy();
    expect(within(tree).getByText('庶務班')).toBeTruthy();
    expect(within(tree).getByText('経理さん')).toBeTruthy();
  });
});
