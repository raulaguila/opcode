package cmd

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"github.com/google/uuid"

	"github.com/raulaguila/opcode/internal/config"
	"github.com/raulaguila/opcode/internal/session"
	"github.com/spf13/cobra"
)

func addResumeFlag(command *cobra.Command) {
	command.Flags().String("resume", "", "Continue the last conversation in this project, or a saved session ID, with the prompt (see also: opcode continue)")
	command.Flags().Lookup("resume").NoOptDefVal = "last"
	command.Args = func(command *cobra.Command, args []string) error {
		_, _, err := resumeRequest(command, args)
		return err
	}
}

// resumeRequest reads --resume and splits the words after it: pflag hands
// "--resume ID" its ID as a word, so a first word that is a session ID is
// taken as one; the other words are the prompt.
func resumeRequest(command *cobra.Command, args []string) (string, []string, error) {
	id, err := command.Flags().GetString("resume")
	if err != nil || !command.Flags().Changed("resume") {
		return id, args, err
	}
	if id == "" {
		return "", nil, fmt.Errorf("use --resume, --resume ID or --resume=ID")
	}
	if id == "last" && len(args) > 0 && sessionID(args[0]) {
		return args[0], args[1:], nil
	}
	return id, args, nil
}

// continueRequest reads "continue [ID] TASK": the conversation to go on
// with ("last" without an ID) and the words of the task.
func continueRequest(args []string) (string, []string) {
	if len(args) > 0 && sessionID(args[0]) {
		return args[0], args[1:]
	}
	return "last", args
}

// sessionID tells a saved conversation's ID from a word of the prompt.
func sessionID(word string) bool {
	_, err := uuid.Parse(word)
	return err == nil
}

func resolveResumeSession(ctx context.Context, cfg *config.Config, requested string, get func(context.Context, string) (session.Session, error), list func(context.Context) ([]session.Session, error)) (session.Session, error) {
	if requested == "" {
		return session.Session{}, nil
	}
	if requested != "last" {
		return get(ctx, requested)
	}
	metadata, id, err := session.NewCatalog(cfg.WorkingDir, cfg.Data.Directory).Snapshot()
	if err != nil {
		return session.Session{}, err
	}
	if id == "" {
		return session.Session{}, nil
	}
	if !metadata[id].Archived {
		saved, err := get(ctx, id)
		if err == nil && saved.ParentSessionID == "" && saved.MessageCount > 0 {
			return saved, nil
		}
		if err != nil && !errors.Is(err, sql.ErrNoRows) {
			return session.Session{}, err
		}
	}
	// The last one was deleted, archived or empty: the newest that remains takes over.
	sessions, err := list(ctx)
	if err != nil {
		return session.Session{}, err
	}
	var newest session.Session
	for _, saved := range sessions {
		if saved.ParentSessionID == "" && saved.MessageCount > 0 && !metadata[saved.ID].Archived && saved.UpdatedAt >= newest.UpdatedAt {
			newest = saved
		}
	}
	return newest, nil
}
