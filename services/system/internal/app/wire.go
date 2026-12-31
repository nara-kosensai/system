//go:build wireinject

package app

import (
	"context"
	"log/slog"

	"github.com/google/wire"

	"github.com/fumikun/hr/libs/go/platform/config"
)

// InitializeServer はサーバーを組み立てる（wire が wire_gen.go を生成する）。
func InitializeServer(ctx context.Context, cfg *config.Config, log *slog.Logger, version Version) (*Server, func(), error) {
	wire.Build(
		PlatformSet,
		SiteSet,
		IdentitySet,
		VotesSet,
		SecuritySet,
		ProgressSet,
		DirectorySet,
		DocumentsSet,
		SubmissionSet,
		NotifySet,
		RateLimitSet,
		RetentionSet,
		AuditSet,
		RetainedSet,
		PrivacySet,
		FilesSet,
		MaterialsSet,
		AccountingSet,
		ShiftSet,
		MapSet,
		OrgSet,
		LicenseSet,
		BuddycomSet,
		InviteSet,
		MCPSet,
		StagingAccessSet,
		AuthSet,
		wire.Struct(new(MetaHandler), "*"),
		wire.Struct(new(APIServer), "*"),
		ProvideAPIHandler,
		ProvideServer,
	)
	return nil, nil, nil
}
