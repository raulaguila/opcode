package cmd

import (
	"fmt"
	"maps"
	"path/filepath"
	"slices"
	"strings"
	"text/tabwriter"

	"github.com/raulaguila/opcode/internal/config"
	"github.com/raulaguila/opcode/internal/llm/mcp"
	"github.com/spf13/cobra"
)

func newMCPCommand() *cobra.Command {
	var cwd string
	root := &cobra.Command{Use: "mcp", Short: "Host the coding agent over MCP or manage external MCP connections",
		Long: `Use opcode mcp serve --config FILE to expose coding tasks to MCP clients.
Use opcode mcp approve to authorize publication locally after review.

MCP servers give the agent tools: the same servers Claude, ChatGPT and other
clients use as plugins work here with every provider and model. A server runs as a
local command (stdio) or is reached at a URL (http or sse). Its tools still ask for
approval, and secrets come from environment variables, never the command line.

login authorizes a server that uses OAuth through the browser (with PKCE), logout
forgets its local credentials and status checks them without connecting. Logging in
grants no permission to run tools.`,
		Example: `  opcode mcp add filesystem -- npx -y @modelcontextprotocol/server-filesystem ~/docs
  opcode mcp add github --url https://api.githubcopilot.com/mcp/ --header-env Authorization=GITHUB_MCP_AUTH
  opcode mcp list
  opcode mcp remove filesystem
  opcode mcp login github`}
	root.PersistentFlags().StringVarP(&cwd, "cwd", "c", ".", "Project directory whose configuration is read")
	for _, action := range []string{"login", "logout", "status"} {
		c := &cobra.Command{Use: action + " SERVER", Short: map[string]string{"login": "Authorize in the browser (OAuth with PKCE)", "logout": "Forget the local OAuth credentials", "status": "Check the local credentials without connecting"}[action], Args: cobra.ExactArgs(1)}
		c.RunE = func(c *cobra.Command, args []string) error {
			return runMCP(c, args, action, cwd)
		}
		root.AddCommand(c)
	}
	root.AddCommand(newMCPInitCommand(), newMCPApplyCommand(), newMCPValidateCommand(), newMCPServeCommand(), newMCPApproveCommand(), newMCPAddCommand(),
		&cobra.Command{Use: "list", Short: "List MCP servers; secrets are never shown", Args: cobra.NoArgs,
			RunE: func(c *cobra.Command, _ []string) error { return listMCP(c, cwd) }},
		&cobra.Command{Use: "remove SERVER", Short: "Remove an MCP server", Args: cobra.ExactArgs(1),
			RunE: func(c *cobra.Command, args []string) error { return removeMCP(c, args[0], cwd) }})
	return root
}

func newMCPAddCommand() *cobra.Command {
	var url, kind string
	var env, envFrom, headerEnv []string
	c := &cobra.Command{Use: "add SERVER [--url URL | -- COMMAND [ARGS...]]", Short: "Add an MCP server run as a command or reached at a URL",
		Args: cobra.MinimumNArgs(1),
		RunE: func(c *cobra.Command, args []string) error {
			c.SilenceUsage = true
			server := config.MCPServer{URL: url, Env: env}
			if dash := c.ArgsLenAtDash(); dash >= 0 {
				if dash != 1 {
					return fmt.Errorf("give the server name before --")
				}
				if len(args) > 1 {
					server.Command, server.Args = args[1], args[2:]
				}
			} else if len(args) > 1 {
				return fmt.Errorf("put the command after --, for example: opcode mcp add NAME -- npx -y PACKAGE")
			}
			switch {
			case url != "" && server.Command != "":
				return fmt.Errorf("give either --url or a command, not both")
			case url != "":
				server.Type = config.MCPType(kind)
			case server.Command == "":
				return fmt.Errorf("give --url URL or -- COMMAND")
			default:
				server.Type = config.MCPStdio
			}
			var err error
			if server.EnvVars, err = pairs(envFrom, "--env-from"); err != nil {
				return err
			}
			if server.HeadersEnv, err = pairs(headerEnv, "--header-env"); err != nil {
				return err
			}
			if err := loadMCPConfig(c, mcpCwd(c)); err != nil {
				return err
			}
			candidate := config.Integration{Kind: "mcp", Name: args[0], MCP: server}
			if err := config.SaveIntegration(candidate); err != nil {
				return err
			}
			fmt.Fprintf(c.OutOrStdout(), "Saved %s · its tools still ask for approval\n", config.IntegrationSummary(candidate))
			return nil
		}}
	c.Flags().StringVar(&url, "url", "", "Address of a remote server")
	c.Flags().StringVar(&kind, "type", "http", "Remote transport: http or sse")
	c.Flags().StringArrayVar(&env, "env", nil, "NAME=VALUE for the command (not for secrets); repeatable")
	c.Flags().StringArrayVar(&envFrom, "env-from", nil, "NAME=VAR: set NAME from your environment variable VAR; repeatable")
	c.Flags().StringArrayVar(&headerEnv, "header-env", nil, "Header=VAR: send the header with the value of VAR; repeatable")
	return c
}

// pairs reads repeatable KEY=VALUE flags.
func pairs(values []string, flag string) (map[string]string, error) {
	if len(values) == 0 {
		return nil, nil
	}
	result := map[string]string{}
	for _, v := range values {
		key, value, ok := strings.Cut(v, "=")
		if !ok || key == "" || value == "" {
			return nil, fmt.Errorf("%s expects KEY=VALUE, got %q", flag, v)
		}
		result[key] = value
	}
	return result, nil
}

func mcpCwd(c *cobra.Command) string {
	cwd, _ := c.Flags().GetString("cwd")
	return cwd
}

func loadMCPConfig(c *cobra.Command, cwd string) error {
	path, err := filepath.Abs(cwd)
	if err != nil {
		return err
	}
	_, err = config.LoadOffline(path)
	return err
}

func listMCP(c *cobra.Command, cwd string) error {
	if err := loadMCPConfig(c, cwd); err != nil {
		return err
	}
	servers := config.Get().MCPServers
	if len(servers) == 0 {
		fmt.Fprintln(c.OutOrStdout(), "No MCP servers. Add one with opcode mcp add.")
		return nil
	}
	w := tabwriter.NewWriter(c.OutOrStdout(), 0, 0, 2, ' ', 0)
	fmt.Fprintln(w, "NAME\tTYPE\tTARGET\tSTATE")
	for _, name := range slices.Sorted(maps.Keys(servers)) {
		s := servers[name]
		kind, target := string(s.Type), s.URL
		if kind == "" || s.Type == config.MCPStdio {
			kind, target = "stdio", strings.Join(append([]string{s.Command}, s.Args...), " ")
		}
		state := "on"
		if s.Disabled {
			state = "off"
		}
		fmt.Fprintf(w, "%s\t%s\t%s\t%s\n", name, kind, target, state)
	}
	return w.Flush()
}

func removeMCP(c *cobra.Command, name, cwd string) error {
	c.SilenceUsage = true
	if err := loadMCPConfig(c, cwd); err != nil {
		return err
	}
	if _, ok := config.Get().MCPServers[name]; !ok {
		return fmt.Errorf("no MCP server named %q", name)
	}
	if err := config.DeleteIntegration(name); err != nil {
		return err
	}
	fmt.Fprintf(c.OutOrStdout(), "Removed MCP server %s\n", name)
	return nil
}

func runMCP(c *cobra.Command, args []string, action, cwd string) error {

	c.SilenceUsage = true
	path, err := filepath.Abs(cwd)
	if err != nil {
		return err
	}
	cfg, err := config.LoadOffline(path)
	if err != nil {
		return err
	}
	server, ok := cfg.MCPServers[args[0]]
	if !ok || server.Disabled {
		return fmt.Errorf("servidor MCP desconhecido ou desativado")
	}
	switch action {
	case "login":
		if err := mcp.LoginMCPOAuth(c.Context(), server, func(link string) error {
			fmt.Fprintln(c.OutOrStdout(), "Abra este endereço para autorizar o MCP (não concede permissão às ferramentas):\n"+link)
			return nil
		}); err != nil {
			return err
		}
		fmt.Fprintln(c.OutOrStdout(), "OAuth autorizado. As ferramentas continuam exigindo aprovação.")
	case "logout":
		if err := mcp.LogoutMCPOAuth(c.Context(), server); err != nil {
			return err
		}
		fmt.Fprintln(c.OutOrStdout(), "Credenciais locais removidas. Para revogar o acesso remoto, use a conta do provedor.")
	case "status":
		ready, err := mcp.MCPOAuthStatus(c.Context(), server)
		if err != nil {
			return err
		}
		fmt.Fprintf(c.OutOrStdout(), "Credenciais OAuth disponíveis: %t\n", ready)
	}
	return nil
}
