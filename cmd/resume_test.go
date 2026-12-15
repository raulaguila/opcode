package cmd

import (
	"context"
	"database/sql"
	"errors"
	"strings"
	"testing"

	"github.com/raulaguila/opcode/internal/config"
	"github.com/raulaguila/opcode/internal/session"
	"github.com/spf13/cobra"
	"github.com/stretchr/testify/require"
)

func TestResumeFlagAcceptsLastAndExistingIDSyntax(t *testing.T) {
	for _, tc := range []struct {
		args []string
		want string
	}{{nil, ""}, {[]string{"--resume"}, "last"}, {[]string{"--resume", "4f8c1d2e-9a7b-4c3d-8e1f-0a2b3c4d5e6f"}, "4f8c1d2e-9a7b-4c3d-8e1f-0a2b3c4d5e6f"}, {[]string{"--resume=saved"}, "saved"}, {[]string{"--resume", "--prompt", "continue"}, "last"}, {[]string{"--resume", "4f8c1d2e-9a7b-4c3d-8e1f-0a2b3c4d5e6f", "--prompt", "continue"}, "4f8c1d2e-9a7b-4c3d-8e1f-0a2b3c4d5e6f"}, {[]string{"--resume", "explique", "isto"}, "last"}} {
		t.Run(strings.Join(tc.args, " "), func(t *testing.T) {
			command := &cobra.Command{Use: "opcode"}
			command.AddCommand(&cobra.Command{Use: "doctor", Run: func(*cobra.Command, []string) { t.Fatal("unexpected subcommand") }})
			addResumeFlag(command)
			command.Flags().String("prompt", "", "")
			command.RunE = func(cmd *cobra.Command, args []string) error {
				got, _, err := resumeRequest(cmd, args)
				require.NoError(t, err)
				require.Equal(t, tc.want, got)
				return nil
			}
			command.SetArgs(tc.args)
			require.NoError(t, command.Execute())
		})
	}
}

func TestResumeLastUsesOnlyCurrentProjectCatalogAndSkipsStaleSessions(t *testing.T) {
	failure := errors.New("read failed")
	for _, tc := range []struct {
		name               string
		result             session.Session
		lookupErr, wantErr error
		wantID             string
		lookups            int
	}{
		{name: "present", result: session.Session{ID: "saved", MessageCount: 1}, wantID: "saved", lookups: 1},
		{name: "empty", result: session.Session{ID: "saved"}, lookups: 1},
		{name: "absent"},
		{name: "archived"},
		{name: "deleted", lookupErr: sql.ErrNoRows, lookups: 1},
		{name: "child", result: session.Session{ID: "saved", ParentSessionID: "parent"}, lookups: 1},
		{name: "storage failure", lookupErr: failure, wantErr: failure, lookups: 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			cfg := resumeLastFixture(t, tc.name)
			lookups := 0
			saved, err := resolveResumeSession(context.Background(), cfg, "last", func(_ context.Context, id string) (session.Session, error) {
				lookups++
				require.Equal(t, "saved", id)
				return tc.result, tc.lookupErr
			}, noSessions)
			require.ErrorIs(t, err, tc.wantErr)
			require.Equal(t, tc.wantID, saved.ID)
			require.Equal(t, tc.lookups, lookups)
		})
	}
}

func resumeLastFixture(t *testing.T, name string) *config.Config {
	t.Helper()
	root := t.TempDir()
	catalog := session.NewCatalog(root, "")
	if name != "absent" {
		require.NoError(t, catalog.SaveDraft("saved", "draft"))
	}
	if name == "archived" {
		require.NoError(t, catalog.Archive("saved", true))
	}
	return &config.Config{WorkingDir: root}
}

func TestExplicitResumePreservesMissingSessionError(t *testing.T) {
	_, err := resolveResumeSession(context.Background(), &config.Config{}, "missing", func(context.Context, string) (session.Session, error) {
		return session.Session{}, sql.ErrNoRows
	}, noSessions)
	require.ErrorIs(t, err, sql.ErrNoRows)
}

func TestResumeRejectsMalformedArguments(t *testing.T) {
	for _, args := range [][]string{{"--resume="}} {
		command := &cobra.Command{Use: "opcode", SilenceErrors: true, SilenceUsage: true}
		addResumeFlag(command)
		command.RunE = func(*cobra.Command, []string) error { t.Fatal("invalid arguments reached startup"); return nil }
		command.SetArgs(args)
		require.Error(t, command.Execute())
	}
}

func TestResumeLastNeverOpensAnotherProjectCatalog(t *testing.T) {
	root, sharedData := t.TempDir(), t.TempDir()
	require.NoError(t, session.NewCatalog(root, sharedData).SaveDraft("other-project", "draft"))
	cfg := &config.Config{WorkingDir: t.TempDir(), Data: config.Data{Directory: sharedData}}
	_, err := resolveResumeSession(context.Background(), cfg, "last", func(context.Context, string) (session.Session, error) {
		t.Fatal("another project's session must never be loaded")
		return session.Session{}, nil
	}, noSessions)
	require.ErrorContains(t, err, "workspace mismatch")
}

func noSessions(context.Context) ([]session.Session, error) { return nil, nil }

func TestResumeLastWithoutCatalogUsesExistingHistory(t *testing.T) {
	cfg := resumeLastFixture(t, "absent")
	saved, err := resolveResumeSession(t.Context(), cfg, "last", nil, func(context.Context) ([]session.Session, error) {
		return []session.Session{{ID: "new", MessageCount: 2, UpdatedAt: 3}, {ID: "old", MessageCount: 1, UpdatedAt: 1}}, nil
	})
	require.NoError(t, err)
	require.Equal(t, "new", saved.ID)
}

func TestResumeLastFallsBackToNewestRemainingConversation(t *testing.T) {
	cfg := resumeLastFixture(t, "present")
	require.NoError(t, session.NewCatalog(cfg.WorkingDir, "").SaveDraft("hidden", "draft"))
	require.NoError(t, session.NewCatalog(cfg.WorkingDir, "").Archive("hidden", true))
	require.NoError(t, session.NewCatalog(cfg.WorkingDir, "").Activate("saved"))
	saved, err := resolveResumeSession(context.Background(), cfg, "last", func(context.Context, string) (session.Session, error) {
		return session.Session{}, sql.ErrNoRows
	}, func(context.Context) ([]session.Session, error) {
		return []session.Session{{ID: "old", MessageCount: 2, UpdatedAt: 1}, {ID: "new", MessageCount: 2, UpdatedAt: 2}, {ID: "child", MessageCount: 2, ParentSessionID: "new", UpdatedAt: 3}, {ID: "hidden", MessageCount: 2, UpdatedAt: 4}, {ID: "unused", UpdatedAt: 5}}, nil
	})
	require.NoError(t, err)
	require.Equal(t, "new", saved.ID)
}

func TestContinueTakesAnIDOnlyWhenItIsOne(t *testing.T) {
	for _, tc := range []struct {
		args  []string
		id    string
		words string
	}{
		{[]string{"agora", "os", "testes"}, "last", "agora os testes"},
		{[]string{"agora os testes"}, "last", "agora os testes"},
		{[]string{"4f8c1d2e-9a7b-4c3d-8e1f-0a2b3c4d5e6f", "agora os testes"}, "4f8c1d2e-9a7b-4c3d-8e1f-0a2b3c4d5e6f", "agora os testes"},
		{[]string{"4f8c1d2e-9a7b-4c3d-8e1f-0a2b3c4d5e6f"}, "4f8c1d2e-9a7b-4c3d-8e1f-0a2b3c4d5e6f", ""}, // the task may come on stdin
		{nil, "last", ""},
	} {
		id, words := continueRequest(tc.args)
		require.Equal(t, tc.id, id, tc.args)
		require.Equal(t, tc.words, strings.Join(words, " "), tc.args)
	}
}
