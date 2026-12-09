package shell

import (
	"context"

	"github.com/raulaguila/opcode/internal/config"
)

type commandCacheKey struct{}
type commandNetworkKey struct{}
type commandSandboxKey struct{}

// WithCommandCache is used by the process manager after command authorization.
func WithCommandCache(ctx context.Context) context.Context {
	return context.WithValue(ctx, commandCacheKey{}, true)
}

// WithApprovedNetwork applies only after a separate, exact-command network grant.
// It does not change configuration or grant access to any other command.
func WithApprovedNetwork(ctx context.Context) context.Context {
	return context.WithValue(ctx, commandNetworkKey{}, true)
}

// WithoutSandbox is for a session the user put on full access.
func WithoutSandbox(ctx context.Context) context.Context {
	return context.WithValue(ctx, commandSandboxKey{}, false)
}

// SandboxSkipped reports a command context approved to run on the host.
func SandboxSkipped(ctx context.Context) bool {
	on, set := ctx.Value(commandSandboxKey{}).(bool)
	return set && !on
}

func NetworkEnabled(ctx context.Context) bool {
	if granted, _ := ctx.Value(commandNetworkKey{}).(bool); granted {
		return true
	}
	cfg := config.Get()
	return cfg != nil && (cfg.Security.Sandbox == "none" || cfg.Security.AllowNetwork)
}
