package cmd

import (
	"errors"
	"fmt"
	"slices"
	"text/tabwriter"

	"github.com/raulaguila/opcode/internal/config"
	"github.com/raulaguila/opcode/internal/llm/models"
	"github.com/spf13/cobra"
)

func newModelCommand() *cobra.Command {
	root := &cobra.Command{Use: "model", Short: "List models and choose the one opcode uses",
		Long: `List the models of the enabled connections (each catalog is queried; nothing is
downloaded and no inference runs) and choose one. --role picks a model for a side job:
task (subtasks), title or summarizer; by default they follow the main model.`,
		Example: `  opcode model list
  opcode model list --provider ollama
  opcode model use profile.ollama.llama3.1:8b
  opcode model use profile.ollama.llama3.2:3b --role title`}
	root.PersistentFlags().StringP("cwd", "c", "", "Project directory")
	root.PersistentFlags().String("provider", "", "Only this connection (ID from opcode provider list)")

	root.AddCommand(&cobra.Command{Use: "list", Args: cobra.NoArgs, Short: "List models of the enabled connections (queries each catalog)", RunE: func(cmd *cobra.Command, _ []string) error {
		if err := loadForSetup(cmd); err != nil {
			return err
		}
		only, _ := cmd.Flags().GetString("provider")
		found, failures := enabledCatalogs(cmd, only)
		active := config.Get().Agents[config.AgentCoder].Model
		w := tabwriter.NewWriter(cmd.OutOrStdout(), 0, 0, 2, ' ', 0)
		fmt.Fprintln(w, "MODEL\tCONTEXT\tUSE")
		for _, m := range found {
			use := "chat"
			if m.EmbeddingOnly() {
				use = "embedding"
			}
			if m.ID == active {
				use += " · in use"
			}
			window := "-"
			if m.ContextWindow >= 1000 {
				window = fmt.Sprintf("%dk", m.ContextWindow/1000)
			} else if m.ContextWindow > 0 {
				window = fmt.Sprint(m.ContextWindow)
			}
			fmt.Fprintf(w, "%s\t%s\t%s\n", m.ID, window, use)
		}
		if err := w.Flush(); err != nil {
			return err
		}
		for _, failure := range failures {
			fmt.Fprintln(cmd.ErrOrStderr(), failure)
		}
		if len(found) == 0 && len(failures) > 0 {
			return errors.New("no catalog answered")
		}
		return nil
	}})

	use := &cobra.Command{Use: "use MODEL", Args: cobra.ExactArgs(1), Short: "Choose the model opcode runs (an ID from opcode model list)", RunE: func(cmd *cobra.Command, args []string) error {
		if err := loadForSetup(cmd); err != nil {
			return err
		}
		only, _ := cmd.Flags().GetString("provider")
		role, _ := cmd.Flags().GetString("role")
		name := config.AgentName(role)
		switch name {
		case config.AgentCoder, config.AgentTask, config.AgentTitle, config.AgentSummarizer:
		default:
			return fmt.Errorf("unknown role %q: coder, task, title or summarizer", role)
		}
		found, failures := enabledCatalogs(cmd, only)
		i := slices.IndexFunc(found, func(m models.Model) bool { return string(m.ID) == args[0] })
		if i < 0 {
			for _, failure := range failures {
				fmt.Fprintln(cmd.ErrOrStderr(), failure)
			}
			return fmt.Errorf("model %q not found; see opcode model list", args[0])
		}
		if found[i].EmbeddingOnly() {
			return fmt.Errorf("%s is an embedding model, not for chat", args[0])
		}
		if err := config.UpdateAgentModelDefinition(name, found[i]); err != nil {
			return err
		}
		fmt.Fprintf(cmd.OutOrStdout(), "%s now runs %s\n", name, found[i].ID)
		return nil
	}}
	use.Flags().String("role", string(config.AgentCoder), "Which job: coder (the main one), task, title or summarizer")
	root.AddCommand(use)
	return root
}

// enabledCatalogs queries the enabled connections (or one); a connection that
// fails is reported, not fatal.
func enabledCatalogs(cmd *cobra.Command, only string) ([]models.Model, []string) {
	cfg := config.Get()
	var found []models.Model
	var failures []string
	query := func(label string, fetch func() ([]models.Model, error)) {
		list, err := fetch()
		if err != nil {
			failures = append(failures, fmt.Sprintf("%s: %v", label, err))
			return
		}
		found = append(found, list...)
	}
	ids := make([]string, 0, len(cfg.ProviderProfiles))
	for id, p := range cfg.ProviderProfiles {
		if (only == "" && !p.Disabled) || only == id {
			ids = append(ids, id)
		}
	}
	slices.Sort(ids)
	for _, id := range ids {
		query(id, func() ([]models.Model, error) {
			list, _, err := queryCatalog(cmd.Context(), config.ProfileModelCatalog(id))
			return list, err
		})
	}
	for id, p := range cfg.Providers {
		if (only == "" && !p.Disabled) || only == string(id) {
			query(string(id), func() ([]models.Model, error) {
				list, _, err := queryCatalog(cmd.Context(), config.ModelCatalog(id))
				return list, err
			})
		}
	}
	if only != "" && len(ids) == 0 && len(found) == 0 && len(failures) == 0 {
		failures = append(failures, fmt.Sprintf("%s: no such connection", only))
	}
	return found, failures
}

func init() { rootCmd.AddCommand(newModelCommand()) }
