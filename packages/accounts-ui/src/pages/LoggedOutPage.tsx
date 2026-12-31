import { Button } from '@kosensai/ui';
import { CheckCircle2 } from 'lucide-react';
import { AuthLayout } from '../components/AuthLayout';

export function LoggedOutPage() {
  return (
    <AuthLayout title="ログアウトしました">
      <div className="flex items-start gap-3 text-sm leading-relaxed">
        <CheckCircle2 className="text-text-success mt-0.5 size-5 shrink-0" aria-hidden />
        <p>このブラウザの Kosensai ID からログアウトしました。</p>
      </div>
      <Button asChild className="w-full">
        <a href="/login">ログインし直す</a>
      </Button>
    </AuthLayout>
  );
}
