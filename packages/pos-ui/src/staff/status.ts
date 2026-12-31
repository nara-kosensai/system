import { TEXTS } from '../lib/texts';

export const statusTabs = [
  { value: 'all', label: 'すべて' },
  { value: 'cooking', label: '調理中' },
  { value: 'ready', label: '受け渡し待ち' },
  { value: 'served', label: TEXTS.kitchen.servedTab },
] as const;
