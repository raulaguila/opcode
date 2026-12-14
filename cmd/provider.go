package cmd

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"slices"
	"strings"
	"text/tabwriter"
	"time"

	"github.com/charmbracelet/x/term"
	"github.com/raulaguila/opcode/internal/config"
	"github.com/raulaguila/opcode/internal/llm/models"
	"github.com/raulaguila/opcode/internal/llm/tools"
	"github.com/spf13/cobra"
)

// Connections and models from the command line: the same configuration
// functions the app's Connections and model picker use.

func loadForSetup(cmd *cobra.Command) error {
	cwd, _ := cmd.Flags().GetString("cwd")
	if cwd == "" {
		cwd, _ = os.Getwd()
	}
	_, err := config.LoadOffline(cwd)
	return err
}

func newProviderCommand() *cobra.Command {
	root := &cobra.Command{Use: "provider", Short: "Add, list, test and remove model connections",
		Long: `A connection is a server that hosts models: Ollama, LM Studio, OpenAI, Anthropic,
Gemini, OpenRouter or any OpenAI-compatible endpoint. Add one, then choose a model
with opcode model use. Keys are never printed and never go on the command line.`,
		Example: `  opcode provider add ollama --preset ollama
  opcode provider add nvidia --preset openai-compatible --url https://integrate.api.nvidia.com/v1 --key-env NVIDIA_API_KEY
  opcode provider list
  opcode provider test nvidia
  opcode provider remove nvidia`}
	root.PersistentFlags().StringP("cwd", "c", "", "Project directory")

	root.AddCommand(&cobra.Command{Use: "list", Args: cobra.NoArgs, Short: "List connections; keys are never shown", RunE: func(cmd *cobra.Command, _ []string) error {
		if err := loadForSetup(cmd); err != nil {
			return err
		}
		return listProviders(cmd.OutOrStdout(), config.Get())
	}})

	var opts providerOptions
	add := &cobra.Command{
		Use:   "add ID",
		Short: "Add a connection, or change one: only the flags given change",
		Long: `Add a connection, or change an existing one: flags not given keep their value.
The catalog is queried before saving (no inference, no download); --no-test skips it.

The key never goes in the command line. Give the name of an environment variable
(--key-env), or pass the key on stdin (--key-stdin): it is kept in the system vault,
or with --key-in-file in the configuration file (mode 0600).`,
		Example: `  opcode provider add ollama --preset ollama
  opcode provider add nvidia --preset openai-compatible --url https://integrate.api.nvidia.com/v1 --key-env NVIDIA_API_KEY
  opcode provider add lab --preset openai-compatible --url https://llm.lab.internal/v1 --tls-insecure
  echo "$KEY" | opcode provider add nvidia --key-stdin
  opcode provider add lab --tls-insecure=false`,
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			if err := loadForSetup(cmd); err != nil {
				return err
			}
			return addProvider(cmd, args[0], opts)
		},
	}
	presets := []string{}
	for _, p := range config.ProviderPresets {
		presets = append(presets, p.ID)
	}
	add.Flags().StringVar(&opts.preset, "preset", "", "Start from a preset: "+strings.Join(presets, ", "))
	add.Flags().StringVar(&opts.name, "name", "", "Display name")
	add.Flags().StringVar(&opts.backend, "backend", "", "Backend: local, openai, anthropic, gemini, openrouter, groq, xai, azure, bedrock, vertexai")
	add.Flags().StringVar(&opts.url, "url", "", "Base URL of the API")
	add.Flags().StringVar(&opts.api, "api", "", "Protocol of an OpenAI-compatible server: chat_completions, responses or ollama")
	add.Flags().StringVar(&opts.keyEnv, "key-env", "", "Read the key from this environment variable")
	add.Flags().BoolVar(&opts.keyStdin, "key-stdin", false, "Read the key from stdin (hidden when typed at a terminal)")
	add.Flags().BoolVar(&opts.keyInFile, "key-in-file", false, "With --key-stdin: keep the key in the configuration file instead of the system vault")
	add.Flags().BoolVar(&opts.noKey, "no-key", false, "The server needs no key")
	add.Flags().BoolVar(&opts.tlsInsecure, "tls-insecure", false, "Accept a self-signed or otherwise unverified HTTPS certificate (HTTPS OpenAI-compatible servers only)")
	add.Flags().BoolVar(&opts.disabled, "disabled", false, "Save the connection switched off")
	add.Flags().Int64Var(&opts.context, "context", 0, "Fixed context window in tokens (0: ask the server)")
	add.Flags().Int64Var(&opts.output, "max-output", 0, "Fixed maximum output tokens (0: default)")
	add.Flags().BoolVar(&opts.noTest, "no-test", false, "Save without querying the catalog first")
	root.AddCommand(add)

	root.AddCommand(&cobra.Command{Use: "test ID", Args: cobra.ExactArgs(1), Short: "Query a connection's catalog (no inference)", RunE: func(cmd *cobra.Command, args []string) error {
		if err := loadForSetup(cmd); err != nil {
			return err
		}
		found, took, err := queryCatalog(cmd.Context(), config.ProfileModelCatalog(args[0]))
		if err != nil {
			return err
		}
		fmt.Fprintf(cmd.OutOrStdout(), "ok: %s · %d model(s), %d for chat · %s\n", args[0], len(found), chatModels(found), took.Round(time.Millisecond))
		return nil
	}})

	root.AddCommand(&cobra.Command{Use: "remove ID", Aliases: []string{"rm"}, Args: cobra.ExactArgs(1), Short: "Remove a connection (refused while a role uses it)", RunE: func(cmd *cobra.Command, args []string) error {
		if err := loadForSetup(cmd); err != nil {
			return err
		}
		if err := config.DeleteProvider(args[0], false); err != nil {
			return err
		}
		fmt.Fprintf(cmd.OutOrStdout(), "removed: %s\n", args[0])
		return nil
	}})
	return root
}

type providerOptions struct {
	preset, name, backend, url, api, keyEnv string
	keyStdin, keyInFile, noKey, tlsInsecure bool
	disabled, noTest                        bool
	context, output                         int64
}

func addProvider(cmd *cobra.Command, id string, opts providerOptions) error {
	changed := cmd.Flags().Changed
	if n := countTrue(changed("key-env"), opts.keyStdin, opts.noKey); n > 1 {
		return errors.New("choose one of --key-env, --key-stdin and --no-key")
	}
	if opts.keyInFile && !opts.keyStdin {
		return errors.New("--key-in-file goes with --key-stdin")
	}
	existing, exists := config.Get().ProviderProfiles[id]
	if exists {
		// The key as written in the file, never one resolved from the environment.
		existing.APIKey = config.StoredProviderKey(id, false)
	}
	profile := existing
	if changed("preset") {
		i := slices.IndexFunc(config.ProviderPresets, func(p config.ProviderPreset) bool { return p.ID == opts.preset })
		if i < 0 {
			return fmt.Errorf("unknown preset %q", opts.preset)
		}
		profile = config.ProviderPresets[i].Profile
		if exists { // a preset resets the endpoint, not the credentials
			profile.APIKey, profile.APIKeyEnv, profile.APIKeyRef = existing.APIKey, existing.APIKeyEnv, existing.APIKeyRef
		}
	}
	if !exists && !changed("preset") && !changed("backend") {
		return errors.New("a new connection needs --preset or --backend")
	}
	set := func(flag string, apply func()) {
		if changed(flag) {
			apply()
		}
	}
	set("name", func() { profile.Name = opts.name })
	set("backend", func() { profile.Backend = models.ModelProvider(opts.backend) })
	set("url", func() { profile.BaseURL = opts.url })
	set("api", func() { profile.API = opts.api })
	set("tls-insecure", func() { profile.TLSInsecure = opts.tlsInsecure })
	set("disabled", func() { profile.Disabled = opts.disabled })
	set("context", func() { profile.ContextWindow = opts.context })
	set("max-output", func() { profile.DefaultMaxTokens = opts.output })
	if profile.Name == "" {
		profile.Name = id
	}
	secret, err := providerCredentials(cmd, opts, &profile)
	if err != nil {
		return err
	}

	if !opts.noTest && !profile.Disabled {
		test := profile
		if secret != "" {
			test.APIKeyRef, test.APIKey = "", secret
		}
		found, took, err := queryCatalog(cmd.Context(), config.TestProviderProfile(id, test))
		if err != nil {
			return fmt.Errorf("%w (nothing saved; --no-test saves anyway)", err)
		}
		fmt.Fprintf(cmd.ErrOrStderr(), "catalog: %d model(s), %d for chat · %s\n", len(found), chatModels(found), took.Round(time.Millisecond))
	}
	if secret != "" {
		err = config.SaveProviderProfileInVault(id, profile, secret)
	} else {
		err = config.SaveProviderProfile(id, profile)
	}
	if err != nil {
		return err
	}
	verb := "added"
	if exists {
		verb = "updated"
	}
	fmt.Fprintf(cmd.OutOrStdout(), "%s: %s · next: opcode model list --provider %s\n", verb, id, id)
	return nil
}

// readSecret reads one line; typed at a terminal it is not echoed.
func readSecret(in io.Reader, prompt io.Writer) (string, error) {
	if f, ok := in.(*os.File); ok && term.IsTerminal(f.Fd()) {
		fmt.Fprint(prompt, "API key: ")
		key, err := term.ReadPassword(f.Fd())
		fmt.Fprintln(prompt)
		return strings.TrimSpace(string(key)), err
	}
	line, err := bufio.NewReader(in).ReadString('\n')
	if err != nil && !errors.Is(err, io.EOF) {
		return "", err
	}
	return strings.TrimSpace(line), nil
}

func listProviders(out io.Writer, cfg *config.Config) error {
	w := tabwriter.NewWriter(out, 0, 0, 2, ' ', 0)
	fmt.Fprintln(w, "ID\tNAME\tBACKEND\tURL\tKEY\tTLS\tSTATE")
	ids := make([]string, 0, len(cfg.ProviderProfiles))
	for id := range cfg.ProviderProfiles {
		ids = append(ids, id)
	}
	slices.Sort(ids)
	active := string(cfg.Agents[config.AgentCoder].Model)
	for _, id := range ids {
		p := cfg.ProviderProfiles[id]
		state := "on"
		if p.Disabled {
			state = "off"
		}
		if strings.HasPrefix(active, "profile."+id+".") {
			state += " · in use"
		}
		tls := "verified"
		if p.TLSInsecure {
			tls = "INSECURE"
		}
		fmt.Fprintf(w, "%s\t%s\t%s\t%s\t%s\t%s\t%s\n", id, p.Name, p.Backend, dash(p.BaseURL), keySource(p.Provider), tls, state)
	}
	for id, p := range cfg.Providers {
		state := "on"
		if p.Disabled {
			state = "off"
		}
		fmt.Fprintf(w, "%s\t(legacy providers entry)\t%s\t%s\t%s\t-\t%s\n", id, id, dash(p.BaseURL), keySource(p), state)
	}
	return w.Flush()
}

// keySource says where the key comes from, never the key.
func keySource(p config.Provider) string {
	switch {
	case p.APIKeyRef != "":
		return "vault"
	case p.APIKeyEnv != "":
		return "$" + p.APIKeyEnv
	case p.APIKey != "":
		return "file"
	}
	return "none"
}

func dash(s string) string {
	if s == "" {
		return "-"
	}
	return s
}

func countTrue(values ...bool) int {
	n := 0
	for _, v := range values {
		if v {
			n++
		}
	}
	return n
}

func queryCatalog(ctx context.Context, fetch func(context.Context) ([]models.Model, error)) ([]models.Model, time.Duration, error) {
	ctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	start := time.Now()
	found, err := fetch(models.WithoutCatalogMetadata(ctx))
	if err != nil {
		return nil, 0, errors.New(tools.RedactCredentials(err.Error()))
	}
	return found, time.Since(start), nil
}

func chatModels(found []models.Model) int {
	n := 0
	for _, m := range found {
		if !m.EmbeddingOnly() {
			n++
		}
	}
	return n
}

func init() { rootCmd.AddCommand(newProviderCommand()) }

func providerCredentials(cmd *cobra.Command, opts providerOptions, profile *config.ProviderProfile) (string, error) {
	secret := ""
	switch {
	case cmd.Flags().Changed("key-env"):
		profile.APIKey, profile.APIKeyEnv, profile.APIKeyRef = "", opts.keyEnv, ""
	case opts.noKey:
		profile.APIKey, profile.APIKeyEnv, profile.APIKeyRef = "", "", ""
	case opts.keyStdin:
		key, err := readSecret(cmd.InOrStdin(), cmd.ErrOrStderr())
		if err != nil {
			return "", err
		}
		if key == "" {
			return "", errors.New("no key on stdin")
		}
		profile.APIKeyEnv = ""
		if opts.keyInFile {
			profile.APIKey, profile.APIKeyRef = key, ""
		} else {
			profile.APIKey, secret = "", key
		}
	}
	return secret, nil
}
