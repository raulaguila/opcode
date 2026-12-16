package cmd

import (
	"strings"

	"github.com/spf13/cobra"
	"github.com/spf13/pflag"
)

// The root help stays short: the flags most runs use and the commands in
// groups. Everything about running a task is in "opcode help run".

var commonFlags = []string{"prompt", "mode", "approval", "output-format", "quiet", "cwd", "debug", "help", "version"}

var helpGroups = []struct {
	id, title string
	commands  []string
}{
	{"setup", "Set up:", []string{"provider", "model", "config", "doctor"}},
	{"interfaces", "Window, server and sessions:", []string{"app", "serve", "attach", "watch"}},
	{"project", "Project and integrations:", []string{"init", "plugin", "index", "mcp", "skill"}},
	{"evaluation", "Evaluation:", []string{"evaluate"}},
}

const runHelp = `Running a task

  opcode [flags] "TASK"         the words after the flags are the task
  opcode -p "TASK"              the same
  CMD | opcode "TASK"           stdin is added to the task
  opcode continue [ID] "TASK"   continue the last conversation in this project, or the
                                session ID (the session_id of the JSON report)

Modes (--mode)
  ask       reads only; explains and answers
  plan      reads and prepares a plan
  execute   edits files and runs commands, each one approved

Approvals
  At a terminal each change asks "[s/N]" (y/yes also accepted) and the agent's questions
  are answered there: a number picks a choice, Enter takes the first, or type an answer.
  With no one to ask (a pipe, CI, another agent, or -q) whatever needs approval is
  refused and questions become assumptions the agent records, unless:
    --approval sandbox   edit the project and run sandboxed commands without asking
    --approval auto      also restore declared dependencies
    --auto-approve       approve everything (unsafe)

Output
  text (default)  the answer on stdout; progress and questions on stderr
  -f json         one versioned report on stdout, also when the run fails:
                  version, outcome, response, error, summary, session_id,
                  files_changed, checks [{name, passed}], resumes, compactions,
                  cost, duration_ms
  outcome is one of: completed, planned, partial, blocked, cost_limit, cancelled, error

Exit codes
  0 completed or planned · 1 error · 2 partial or blocked · 3 cost limit · 130 cancelled

Limits
  --max-steps and --tool-budget reset on automatic resume (up to three resumes).
  --max-seconds covers the whole turn. --max-cost uses the estimated session total,
  including earlier turns. The last response can exceed the limit.

Task contract (optional)
  --task-kind explain|plan|change|verify with --target FILE, --accept "CRITERION" and
  --check NAME (a check configured in the project) states what done means; the run
  cannot complete while a required check fails.

`

func organizeHelp(root *cobra.Command) {
	for _, g := range helpGroups {
		root.AddGroup(&cobra.Group{ID: g.id, Title: g.title})
		for _, name := range g.commands {
			if c, _, err := root.Find([]string{name}); err == nil && c != root {
				c.GroupID = g.id
			}
		}
	}

	// Only the root's flag list is cut; its subcommands keep cobra's own.
	cobra.AddTemplateFunc("localFlagUsages", func(c *cobra.Command) string {
		if c.HasParent() {
			return c.LocalFlags().FlagUsages()
		}
		common := pflag.NewFlagSet("common", pflag.ContinueOnError)
		for _, name := range commonFlags {
			if f := c.LocalFlags().Lookup(name); f != nil {
				common.AddFlag(f)
			}
		}
		return common.FlagUsages() + "\nLimits, task contract, --resume, --reset and every other flag: opcode help run\n"
	})
	usage := root.UsageTemplate()
	const flags = "{{.LocalFlags.FlagUsages | trimTrailingWhitespaces}}"
	if !strings.Contains(usage, flags) {
		panic("cobra usage template changed: update organizeHelp")
	}
	root.SetUsageTemplate(strings.Replace(usage, flags, "{{localFlagUsages . | trimTrailingWhitespaces}}", 1))

	// "help run" is a topic of the help command, not a subcommand: a task may
	// start with the word "run".
	root.SetHelpCommand(&cobra.Command{
		Use:   "help [command | run]",
		Short: "Help for a command; help run: running a task in full",
		Run: func(c *cobra.Command, args []string) {
			if len(args) == 1 && args[0] == "run" {
				c.Print(runHelp + "Flags\n" + root.LocalFlags().FlagUsages())
				return
			}
			target, _, err := root.Find(args)
			if target == nil || err != nil {
				target = root
			}
			target.InitDefaultHelpFlag()
			_ = target.Help()
		},
	})
}
