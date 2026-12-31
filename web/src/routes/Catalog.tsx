import { useState } from 'react';
import { useLoaderData } from 'react-router';
import type { Catalog } from '../api';
import { Page, PageHeader } from '@/components/Page';
import {
  Table,
  TableBody,
  TableCell,
  TableHead,
  TableHeader,
  TableRow,
  Tabs,
  TabsList,
  TabsTrigger,
} from '@kosensai/ui';
import { mdhm } from '@/lib/datetime';
import { TEXTS } from '@/lib/texts';

const T = TEXTS.catalog;

export type CatalogData = { catalog: Catalog };

type View = 'shops' | 'menu' | 'exhibitions';

const yen = (n: number) => `¥${n.toLocaleString('ja-JP')}`;

export function Catalog() {
  const { catalog } = useLoaderData<CatalogData>();
  const [view, setView] = useState<View>('shops');

  const menuCount = catalog.shops.reduce((n, s) => n + s.menu.length, 0);
  const views: { id: View; label: string; count: number }[] = [
    { id: 'shops', label: T.shopsView, count: catalog.shops.length },
    { id: 'menu', label: T.menuView, count: menuCount },
    { id: 'exhibitions', label: T.exhibitsView, count: catalog.exhibitions.length },
  ];

  return (
    <Page wide>
      <PageHeader title={T.catalogTitle} note={T.catalogNote(mdhm(catalog.fetchedAt))} refresh />

      <Tabs value={view} onValueChange={(v) => setView(v as typeof view)}>
        <TabsList className="w-full sm:w-fit">
          {views.map((v) => (
            <TabsTrigger key={v.id} value={v.id} className="h-9 flex-1 sm:flex-none">
              {v.label}（{v.count}）
            </TabsTrigger>
          ))}
        </TabsList>
      </Tabs>

      {view === 'shops' && (
        <Table stack>
          <TableHeader>
            <TableRow>
              <TableHead className="w-24">{T.placeCol}</TableHead>
              <TableHead>{T.itemsCol}</TableHead>
              <TableHead>{TEXTS.common.backOrgs}</TableHead>
              <TableHead className="w-24 text-right">{T.menuCountCol}</TableHead>
            </TableRow>
          </TableHeader>
          <TableBody>
            {catalog.shops.map((s) => (
              <TableRow key={s.id}>
                <TableCell data-label={T.placeCol}>{s.location}</TableCell>
                <TableCell data-label={T.itemsCol} className="font-medium">
                  {s.name}
                </TableCell>
                <TableCell data-label={TEXTS.common.backOrgs}>{s.org}</TableCell>
                <TableCell data-label={T.menuCountCol} className="text-right tabular-nums">
                  {s.menu.length}
                </TableCell>
              </TableRow>
            ))}
          </TableBody>
        </Table>
      )}

      {view === 'menu' && (
        <Table stack>
          <TableHeader>
            <TableRow>
              <TableHead className="w-24">{T.placeCol}</TableHead>
              <TableHead>{T.shopsView}</TableHead>
              <TableHead>{T.menuView}</TableHead>
              <TableHead className="w-24 text-right">{T.priceCol}</TableHead>
              <TableHead>{T.descCol}</TableHead>
            </TableRow>
          </TableHeader>
          <TableBody>
            {catalog.shops.flatMap((s) =>
              s.menu.map((m) => (
                <TableRow key={`${s.id}/${m.id}`}>
                  <TableCell data-label={T.placeCol}>{s.location}</TableCell>
                  <TableCell data-label={T.shopsView}>{s.name}</TableCell>
                  <TableCell data-label={T.menuView} className="font-medium">
                    {m.name}
                  </TableCell>
                  <TableCell data-label={T.priceCol} className="text-right tabular-nums">
                    {yen(m.price)}
                  </TableCell>
                  <TableCell data-label={T.descCol} className="text-muted-foreground">
                    {m.description}
                  </TableCell>
                </TableRow>
              )),
            )}
          </TableBody>
        </Table>
      )}

      {view === 'exhibitions' && (
        <Table stack>
          <TableHeader>
            <TableRow>
              <TableHead className="w-32">{T.placeCol}</TableHead>
              <TableHead>{T.exhibitsView}</TableHead>
              <TableHead>{T.summaryCol}</TableHead>
            </TableRow>
          </TableHeader>
          <TableBody>
            {catalog.exhibitions.map((e) => (
              <TableRow key={e.id}>
                <TableCell data-label={T.placeCol}>{e.location}</TableCell>
                <TableCell data-label={T.exhibitsView} className="font-medium">
                  {e.name}
                </TableCell>
                <TableCell data-label={T.summaryCol} className="text-muted-foreground">
                  {e.summary}
                </TableCell>
              </TableRow>
            ))}
          </TableBody>
        </Table>
      )}
    </Page>
  );
}
