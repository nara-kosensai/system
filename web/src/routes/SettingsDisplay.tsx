import { Page, PageHeader } from '@/components/Page';
import { setDesign, useDesign, type Design } from '@/lib/design';
import { TEXTS } from '@/lib/texts';
import { setTheme, useTheme, type Theme } from '@/lib/theme';
import { FieldLegend, FieldSet, Label, Radio, RadioGroup } from '@kosensai/ui';

const T = TEXTS.settings;

const THEME_OPTIONS: [Theme, string][] = [
  ['system', T.themeSystemOption],
  ['light', T.themeLightOption],
  ['dark', TEXTS.settings.dark],
];

const DESIGN_OPTIONS: [Design, string][] = [
  ['current', TEXTS.settings.currentDesign],
  ['new', TEXTS.settings.newDesign],
];

/** 表示（外観とデザイン）。設定の「表示」から入る */
export function SettingsDisplay() {
  const theme = useTheme();
  const design = useDesign();
  return (
    <Page width="mid">
      <PageHeader title={T.displayTitle} back={{ to: '/settings', label: TEXTS.settingsData.dataBackToSettings }} />
      <FieldSet className="bg-card gap-2 rounded-lg border px-4 py-3">
        <FieldLegend className="text-sm font-medium">{TEXTS.settings.appearance}</FieldLegend>
        <RadioGroup className="gap-1" value={theme} onValueChange={(v) => setTheme(v as Theme)}>
          {THEME_OPTIONS.map(([value, label]) => (
            <Label key={value} className="flex min-h-11 items-center gap-2 font-normal">
              <Radio value={value} />
              {label}
            </Label>
          ))}
        </RadioGroup>
      </FieldSet>
      <FieldSet className="bg-card gap-2 rounded-lg border px-4 py-3">
        <FieldLegend className="text-sm font-medium">{TEXTS.settings.screenDesign}</FieldLegend>
        <RadioGroup className="gap-1" value={design} onValueChange={(v) => setDesign(v as Design)}>
          {DESIGN_OPTIONS.map(([value, label]) => (
            <Label key={value} className="flex min-h-11 items-center gap-2 font-normal">
              <Radio value={value} />
              {label}
            </Label>
          ))}
        </RadioGroup>
      </FieldSet>
    </Page>
  );
}
