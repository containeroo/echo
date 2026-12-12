package bootstrap

import (
	"context"
	"fmt"
	"log/slog"
	"slices"

	appkitauth "github.com/containeroo/appkit/auth"
	"github.com/containeroo/appkit/auth/proxy"

	"github.com/containeroo/echo/internal/cli"
	"github.com/containeroo/echo/internal/http/auth"
)

// newAuthentication initializes browser authentication using the configured identity policy.
func newAuthentication(ctx context.Context, cfg cli.Flags, infrastructure *Infrastructure, logger *slog.Logger) (*auth.Service, error) {
	settings, err := authenticationConfig(cfg)
	if err != nil {
		return nil, fmt.Errorf("resolve authentication settings: %w", err)
	}

	settings.Logger = logger

	identity, err := auth.New(ctx, settings, infrastructure.store)
	if err != nil {
		return nil, fmt.Errorf("configure browser authentication: %w", err)
	}

	return identity, nil
}

// authenticationConfig translates parsed deployment settings into effective authentication policy.
func authenticationConfig(cfg cli.Flags) (auth.Config, error) {
	settings := auth.Config{
		Mode:                  cfg.Authentication.Mode,
		PublicURL:             cfg.Server.PublicURL,
		RoutePrefix:           cfg.Server.RoutePrefix,
		SessionLifetime:       cfg.Authentication.SessionLifetime,
		LocalLogin:            cfg.Authentication.LocalLogin,
		AllowUserRegistration: cfg.Authentication.AllowUserRegistration,
		AllowedGroups:         slices.Clone(cfg.AllowedGroups),
		SetupToken:            cfg.SetupToken,
		OIDC:                  cfg.OIDC,
	}
	if settings.Mode != appkitauth.ModeProxy {
		return settings, nil
	}

	cidrs := slices.Clone(cfg.Proxy.TrustedCIDRs)

	overrides := cfg.Proxy.DeploymentOverrides(cfg.Overrides)
	if overrides.TrustedCIDRs == nil {
		overrides.TrustedCIDRs = &cidrs
	}

	resolved, err := proxy.Resolve(proxy.Options{Overrides: overrides})
	if err != nil {
		return auth.Config{}, err
	}

	settings.Proxy = resolved

	return settings, nil
}
