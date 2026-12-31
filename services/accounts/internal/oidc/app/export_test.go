package app

import "context"

// SignForTest は試験で、この Provider の署名鍵で JWT を作る（期限切れの id_token_hint を作るため）。
func (s *Service) SignForTest(ctx context.Context, claims any) (string, error) {
	return s.signJWT(ctx, "JWT", claims)
}
