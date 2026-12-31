import { useRef, useState } from 'react';
import { useLoaderData, useNavigate } from 'react-router';
import {
  Button,
  Input,
  Label,
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
  toast,
} from '@kosensai/ui';
import { GradeSelect } from '@/components/GradeSelect';
import { ErrorAlert, Notice, Page, PageHeader } from '@/components/Page';
import { ProblemError } from '@/lib/auth';
import { gradeApi, SHOP_REPRESENTATIVE_GRADE, type MyGrade } from '@/lib/grade';
import { ORG_KIND_LABELS } from '@/lib/participationsAdmin';
import {
  myParticipationApi,
  kindLabel,
  ruleMessage,
  takenKinds,
  type MyParticipation,
  type ParticipationKind,
} from '@/lib/orgs';
import { TEXTS } from '@/lib/texts';

export type OrgCreateData = { participations: MyParticipation[]; grade?: MyGrade | null };

const KINDS: ParticipationKind[] = ['exhibit', 'shop', 'stage'];
const ORG_KINDS = Object.keys(ORG_KIND_LABELS) as (keyof typeof ORG_KIND_LABELS)[];
const LABEL = TEXTS.orgCreate;

/** 作れなかった理由を、次に何をすればよいかの文言にする */
function createError(e: unknown): string {
  if (e instanceof ProblemError) {
    if (e.status === 403) return LABEL.notStudent;
    if (e.problem === 'deadline-passed') return LABEL.deadline;
    if (e.status === 409) return ruleMessage(e.rule);
  }
  return LABEL.failed;
}

/**
 * 学生が団体を自分で作る（10-FR-79）。作った人が代表者になり、そのまま構成員の画面へ移って招待コードを配れる。
 * 今年度に構成員として入っている区分は選べない（区分ごとに団体は一つ）。
 */
export function OrgCreate() {
  const { participations, grade: registered } = useLoaderData<OrgCreateData>();
  const navigate = useNavigate();
  const [kind, setKind] = useState<ParticipationKind | ''>('');
  const [orgKind, setOrgKind] = useState<string>('club');
  const [orgName, setOrgName] = useState('');
  const [name, setName] = useState('');
  // 模擬店の代表者には学年の登録が要る（10-FR-43）。登録済みの学年を初めから入れておき、変えたら作る前に登録する
  const [savedGrade, setSavedGrade] = useState(registered?.grade ?? null);
  const [grade, setGrade] = useState(savedGrade);
  const [error, setError] = useState('');
  const [busy, setBusy] = useState(false);
  // 連打で二つ作らないように、送信中は ref でも止める（state は描き直すまで変わらないため）
  const sending = useRef(false);

  const taken = takenKinds(participations);
  const available = KINDS.filter((k) => !taken.includes(k));
  const selected = available.includes(kind as ParticipationKind)
    ? (kind as ParticipationKind)
    : available[0];
  const tooYoung = selected === 'shop' && grade !== null && grade < SHOP_REPRESENTATIVE_GRADE;
  const gradeOk = selected !== 'shop' || (grade !== null && !tooYoung);
  const ready = gradeOk && selected !== undefined && orgName.trim() !== '' && name.trim() !== '';

  const submit = async (e: React.FormEvent) => {
    e.preventDefault();
    if (sending.current || !selected) return;
    sending.current = true;
    setBusy(true);
    setError('');
    try {
      if (selected === 'shop' && grade !== null && grade !== savedGrade) {
        await gradeApi.set(grade);
        setSavedGrade(grade);
      }
      const r = await myParticipationApi.create({
        kind: selected,
        organizationKind: orgKind,
        organizationName: orgName.trim(),
        name: name.trim(),
      });
      toast.success(LABEL.created);
      void navigate(`/orgs/${r.id}/members`, { replace: true });
    } catch (err) {
      setError(createError(err));
    } finally {
      sending.current = false;
      setBusy(false);
    }
  };

  return (
    <Page width="mid">
      <PageHeader title={LABEL.title} back={{ to: '/orgs', label: TEXTS.common.backOrgs }} />
      {available.length === 0 ? (
        <Notice kind="info" title={LABEL.cannotCreate}>
          {LABEL.allTaken}
        </Notice>
      ) : (
        <form onSubmit={(e) => void submit(e)} className="grid max-w-sm gap-4">
          {error && <ErrorAlert>{error}</ErrorAlert>}
          <div className="grid gap-2">
            <Label htmlFor="org-create-kind">{LABEL.kind}</Label>
            <Select value={selected} onValueChange={(v) => v && setKind(v)} disabled={busy}>
              <SelectTrigger id="org-create-kind" className="h-11 sm:h-9">
                <SelectValue />
              </SelectTrigger>
              <SelectContent>
                {available.map((k) => (
                  <SelectItem key={k} value={k}>
                    {kindLabel(k)}
                  </SelectItem>
                ))}
              </SelectContent>
            </Select>
          </div>
          {selected === 'shop' && (
            <div className="grid gap-2">
              <Label htmlFor="org-create-grade">{LABEL.grade}</Label>
              <GradeSelect
                id="org-create-grade"
                value={grade}
                onChange={setGrade}
                disabled={busy}
              />
              <p
                role={tooYoung ? 'alert' : undefined}
                className={tooYoung ? 'text-destructive text-sm' : 'text-muted-foreground text-sm'}
              >
                {LABEL.gradeNote}
              </p>
            </div>
          )}
          <div className="grid gap-2">
            <Label htmlFor="org-create-org-kind">{LABEL.orgKind}</Label>
            <Select value={orgKind} onValueChange={(v) => v && setOrgKind(v)} disabled={busy}>
              <SelectTrigger id="org-create-org-kind" className="h-11 sm:h-9">
                <SelectValue />
              </SelectTrigger>
              <SelectContent>
                {ORG_KINDS.map((k) => (
                  <SelectItem key={k} value={k}>
                    {ORG_KIND_LABELS[k]}
                  </SelectItem>
                ))}
              </SelectContent>
            </Select>
          </div>
          <div className="grid gap-2">
            <Label htmlFor="org-create-org-name">{LABEL.orgName}</Label>
            <Input
              id="org-create-org-name"
              value={orgName}
              onChange={(e) => setOrgName(e.target.value)}
              maxLength={100}
              disabled={busy}
            />
          </div>
          <div className="grid gap-2">
            <Label htmlFor="org-create-name">{LABEL.name}</Label>
            <Input
              id="org-create-name"
              value={name}
              onChange={(e) => setName(e.target.value)}
              maxLength={100}
              disabled={busy}
            />
          </div>
          <Button type="submit" disabled={busy || !ready}>
            {LABEL.create}
          </Button>
        </form>
      )}
    </Page>
  );
}
