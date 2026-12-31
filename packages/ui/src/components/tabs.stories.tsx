import type { Meta, StoryObj } from '@storybook/react-vite';
import { TabsContent, TabsList, TabsTrigger, Tabs } from './tabs';

const meta = {
  title: 'Navigation/Tabs',
  component: Tabs,
  tags: ['autodocs'],
} satisfies Meta<typeof Tabs>;

export default meta;
type Story = StoryObj<typeof meta>;

export const Default: Story = {
  render: () => (
    <Tabs defaultValue="day1" className="w-full max-w-xl">
      <TabsList>
        <TabsTrigger value="day1">第1日</TabsTrigger>
        <TabsTrigger value="day2">第2日</TabsTrigger>
        <TabsTrigger value="day3">後片付け</TabsTrigger>
      </TabsList>
      <TabsContent value="day1">
        <p className="text-sm leading-6">第1日の担当は 42 人です。</p>
      </TabsContent>
      <TabsContent value="day2">
        <p className="text-sm leading-6">第2日の担当は 38 人です。</p>
      </TabsContent>
      <TabsContent value="day3">
        <p className="text-sm leading-6">後片付けの担当は 12 人です。</p>
      </TabsContent>
    </Tabs>
  ),
};

export const ManyTabsScroll: Story = {
  render: () => (
    <Tabs defaultValue="a" className="w-80">
      <TabsList>
        {['模擬店 A', '模擬店 B', '模擬店 C', '模擬店 D', '模擬店 E', '模擬店 F'].map((name, i) => (
          <TabsTrigger key={name} value={String.fromCharCode(97 + i)}>
            {name}
          </TabsTrigger>
        ))}
      </TabsList>
    </Tabs>
  ),
};
