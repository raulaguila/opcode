package cmd

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"text/tabwriter"

	"github.com/raulaguila/opcode/internal/config"
	"github.com/raulaguila/opcode/internal/extensions"
	"github.com/spf13/cobra"
)

func newSkillCommand() *cobra.Command {
	root := &cobra.Command{Use: "skill", Short: "Add, list and remove skills",
		Long: `A skill is a folder with a SKILL.md: instructions the agent reads when a task
calls for them. Skills are text, so one skill works with every provider and model.
They never grant tools or permissions.

Use one in a task with opcode "/skill NAME TASK"; the model never turns one on
by itself.

opcode skill add takes one skill folder, copied to ~/.local/share/opcode/skills,
or a folder of skills, used where it is (for example ~/.claude/skills).`,
		Example: `  opcode skill add ./my-skill
  opcode skill add ~/.claude/skills
  opcode skill list
  opcode "/skill my-skill review the last commit"
  opcode skill remove my-skill`}
	root.PersistentFlags().StringP("cwd", "c", "", "Project directory")
	root.AddCommand(
		&cobra.Command{Use: "add PATH", Short: "Copy one skill folder, or use a folder of skills in place", Args: cobra.ExactArgs(1),
			RunE: func(cmd *cobra.Command, args []string) error { return addSkill(cmd, args[0]) }},
		&cobra.Command{Use: "list", Short: "List skills and the folders they come from", Args: cobra.NoArgs,
			RunE: func(cmd *cobra.Command, _ []string) error { return listSkills(cmd) }},
		&cobra.Command{Use: "remove NAME|PATH", Short: "Delete a copied skill, or stop using a folder of skills", Args: cobra.ExactArgs(1),
			RunE: func(cmd *cobra.Command, args []string) error { return removeSkill(cmd, args[0]) }},
	)
	return root
}

func addSkill(cmd *cobra.Command, arg string) error {
	cmd.SilenceUsage = true
	if err := loadForSetup(cmd); err != nil {
		return err
	}
	path, err := filepath.Abs(arg)
	if err != nil {
		return err
	}
	dirs := config.Get().Extensions.Skills
	if _, err := os.Stat(filepath.Join(path, "SKILL.md")); err != nil {
		// A folder of skills: use it where it is.
		found, err := extensions.Discover(cmd.Context(), []string{path})
		if err != nil {
			return err
		}
		if len(found) == 0 {
			return fmt.Errorf("no SKILL.md in %s or in its subfolders", path)
		}
		if !slices.Contains(dirs, path) {
			if err := config.SaveSkillDirectories(append(slices.Clone(dirs), path)); err != nil {
				return err
			}
		}
		fmt.Fprintf(cmd.OutOrStdout(), "Using %d skill(s) from %s\n", len(found), path)
		return nil
	}
	home, err := config.SkillsDirectory()
	if err != nil {
		return err
	}
	target := filepath.Join(home, filepath.Base(path))
	if _, err := os.Lstat(target); err == nil {
		return fmt.Errorf("%s is already installed; remove it first", filepath.Base(path))
	}
	if err := os.MkdirAll(home, 0o700); err != nil {
		return err
	}
	if err := os.CopyFS(target, os.DirFS(path)); err != nil {
		os.RemoveAll(target)
		return fmt.Errorf("cannot copy the skill: %w", err)
	}
	// Validate everything installed, the new copy included; undo the copy if it fails.
	found, err := extensions.Discover(cmd.Context(), []string{home})
	if err == nil && !slices.Contains(dirs, home) {
		err = config.SaveSkillDirectories(append(slices.Clone(dirs), home))
	}
	if err != nil {
		os.RemoveAll(target)
		return err
	}
	for _, s := range found {
		if filepath.Dir(s.Path) == target {
			fmt.Fprintf(cmd.OutOrStdout(), "Installed skill %s in %s\n", s.Name, target)
		}
	}
	return nil
}

func listSkills(cmd *cobra.Command) error {
	if err := loadForSetup(cmd); err != nil {
		return err
	}
	dirs := config.Get().Extensions.Skills
	if len(dirs) == 0 {
		fmt.Fprintln(cmd.OutOrStdout(), "No skills. Add one with opcode skill add PATH.")
		return nil
	}
	w := tabwriter.NewWriter(cmd.OutOrStdout(), 0, 0, 2, ' ', 0)
	fmt.Fprintln(w, "NAME\tFOLDER\tDESCRIPTION")
	for _, dir := range dirs {
		found, err := extensions.Discover(cmd.Context(), []string{dir})
		if err != nil {
			fmt.Fprintf(w, "-\t%s\terror: %v\n", dir, err)
			continue
		}
		for _, s := range found {
			description := []rune(s.Description)
			if len(description) > 70 {
				description = append(description[:67], []rune("...")...)
			}
			fmt.Fprintf(w, "%s\t%s\t%s\n", s.Name, dir, dash(string(description)))
		}
	}
	return w.Flush()
}

func removeSkill(cmd *cobra.Command, arg string) error {
	cmd.SilenceUsage = true
	if err := loadForSetup(cmd); err != nil {
		return err
	}
	dirs := config.Get().Extensions.Skills
	if path, err := filepath.Abs(arg); err == nil && slices.Contains(dirs, path) {
		if err := config.SaveSkillDirectories(slices.DeleteFunc(slices.Clone(dirs), func(d string) bool { return d == path })); err != nil {
			return err
		}
		fmt.Fprintf(cmd.OutOrStdout(), "Stopped using skills from %s (the folder is untouched)\n", path)
		return nil
	}
	home, err := config.SkillsDirectory()
	if err != nil {
		return err
	}
	found, err := extensions.Discover(cmd.Context(), dirs)
	if err != nil {
		return err
	}
	for _, s := range found {
		folder := filepath.Dir(s.Path)
		if s.Name != arg && filepath.Base(folder) != arg {
			continue
		}
		// Only copies opcode made are deleted; other folders are only unlisted.
		if filepath.Dir(folder) != home {
			return fmt.Errorf("%s comes from %s; opcode skill remove %s stops using that folder", s.Name, filepath.Dir(folder), filepath.Dir(folder))
		}
		if err := os.RemoveAll(folder); err != nil {
			return err
		}
		fmt.Fprintf(cmd.OutOrStdout(), "Removed skill %s\n", s.Name)
		return nil
	}
	return fmt.Errorf("no skill or skill folder named %q", arg)
}

func init() { rootCmd.AddCommand(newSkillCommand()) }
