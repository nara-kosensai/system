import { useState } from 'react';
import { useLoaderData, useNavigate } from 'react-router';
import { confirmOnboarding, type Onboarding as OnboardingData } from '../api';
import { ErrorAlert, Page } from '@/components/Page';
import {
  Button,
  Card,
  CardContent,
  CardFooter,
  CardHeader,
  CardTitle,
  Checkbox,
  Label,
} from '@kosensai/ui';
import { Logo } from '@/components/Logo';
import { useAction } from '@/lib/useAction';
import { TEXTS } from '@/lib/texts';

const T = TEXTS.onboarding;

export function Onboarding() {
  const { roles } = useLoaderData<OnboardingData>();
  const [checked, setChecked] = useState(false);
  const navigate = useNavigate();
  const { run, pending, error } = useAction();
  const none = roles.length === 0;

  const submit = () => run(confirmOnboarding, { onSuccess: () => void navigate('/') });

  return (
    <Page>
      <Logo className="flex h-10 justify-center" />
      <Card>
        <CardHeader>
          <CardTitle>{none ? T.onboardingTitle : T.shiftPreferenceRolesTitle}</CardTitle>
        </CardHeader>
        <CardContent className="space-y-4">
          {none ? (
            <p className="text-sm">{T.noPreferenceRolesNote}</p>
          ) : (
            <>
              <ul className="list-disc pl-5">
                {roles.map((r) => (
                  <li key={r.departmentId}>{r.name}</li>
                ))}
              </ul>
              <div className="flex items-center gap-2">
                <Checkbox
                  id="confirm"
                  checked={checked}
                  onCheckedChange={(v) => setChecked(v === true)}
                />
                <Label htmlFor="confirm">{T.confirmedContentCheckbox}</Label>
              </div>
            </>
          )}
          {error && <ErrorAlert>{error}</ErrorAlert>}
        </CardContent>
        <CardFooter>
          <Button
            className="w-full sm:w-fit"
            disabled={(!none && !checked) || pending}
            onClick={() => void submit()}
          >
            {none ? T.startButton : T.confirmAndContinueButton}
          </Button>
        </CardFooter>
      </Card>
    </Page>
  );
}
