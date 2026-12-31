import { isRouteErrorResponse, Link, Navigate, useLocation, useRouteError } from 'react-router';
import { ApiError } from '../api';
import { Page } from '@/components/Page';
import { Button, Card, CardContent, CardHeader, CardTitle } from '@kosensai/ui';
import { logout } from '@/lib/auth';
import { TEXTS } from '@/lib/texts';

const T = TEXTS.routeError;

/** 読み込みに失敗したとき・権限がないとき・画面がないときの表示。React Router の英語のエラー画面の代わり */
export function RouteError() {
  const error = useRouteError();
  const { pathname, search } = useLocation();
  const status = error instanceof ApiError || isRouteErrorResponse(error) ? error.status : null;

  // ログインの有効期限切れ。ログインのあと、この画面に戻る
  if (status === 401)
    return <Navigate to={`/login?next=${encodeURIComponent(pathname + search)}`} replace />;

  const [title, message] =
    status === 403
      ? [TEXTS.common.noPermission, T.noPermissionToOpen]
      : isRouteErrorResponse(error) && status === 404
        ? [TEXTS.routeError.notFound, T.urlInvalidOrRemoved]
        : [
            T.displayFailedTitle,
            error instanceof Error && error.message ? error.message : T.unexpectedError,
          ];

  return (
    <Page>
      <Card>
        <CardHeader>
          <CardTitle>{title}</CardTitle>
        </CardHeader>
        <CardContent className="space-y-4">
          <p className="text-sm">{message}</p>
          <div className="flex flex-wrap gap-2">
            {status !== 403 && status !== 404 && (
              <Button onClick={() => window.location.reload()}>{T.reloadButton}</Button>
            )}
            <Button variant={status === 403 || status === 404 ? 'default' : 'outline'} asChild>
              <Link to="/">{T.backToHomeButton}</Link>
            </Button>
            {status === 403 && (
              <Button variant="outline" onClick={() => void logout()}>
                {T.loginAsOtherAccount}
              </Button>
            )}
          </div>
        </CardContent>
      </Card>
    </Page>
  );
}
