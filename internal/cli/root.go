// Package cli implements paner's command line.
package cli

import (
	"errors"
	"fmt"
	"os"
	"strings"

	"github.com/acristoffers/paner/internal/config"
	"github.com/acristoffers/paner/internal/engine"
	"github.com/acristoffers/paner/internal/plain"
	"github.com/acristoffers/paner/internal/theme"
	"github.com/acristoffers/paner/internal/ui"
	"github.com/acristoffers/paner/internal/version"
	"github.com/spf13/cobra"
	"golang.org/x/term"
	"gopkg.in/yaml.v3"
)

var RootCmd = &cobra.Command{
	Use:   "paner [PATH...]",
	Short: "Runs the shell steps described in YAML files, in a terminal UI",
	Long: `Runs the shell steps described in YAML files, in parallel as their dependencies allow,
in a terminal UI that lists the steps and shows the output of the selected one.

PATH is a YAML file or a directory of them; it defaults to paner.yml or paner.yaml in the
current directory. The steps wait to be started from the UI, unless --autostart is given or
the configuration sets autostart: true. Without a terminal, or with --no-tui, every step
runs at once and the output is printed line by line.`,
	SilenceUsage:  true,
	SilenceErrors: true,
	Args:          cobra.ArbitraryArgs,
	RunE:          runRoot,
}

func runRoot(cmd *cobra.Command, args []string) error {
	flags := cmd.Flags()
	if v, _ := flags.GetBool("version"); v {
		fmt.Printf("Version %s\n", version.Version)
		return nil
	}
	if v, _ := flags.GetBool("list-themes"); v {
		fmt.Print("The available themes and the name you should use with the --theme option are:\n\n")
		for _, th := range theme.AvailableThemes {
			fmt.Printf("%20s %s\n", th.Name, th.Handle)
		}
		fmt.Print("\n\nYou can also specify the path to a YAML file with the following format:\n\n")
		bytes, _ := yaml.Marshal(theme.DraculaTheme)
		fmt.Println(string(bytes))
		return nil
	}
	if handle, _ := flags.GetString("dump-theme"); handle != "" {
		th, err := theme.ThemeForName(handle)
		if err != nil {
			return errors.New("the selected theme does not exist")
		}
		bytes, err := yaml.Marshal(&th)
		if err != nil {
			return err
		}
		fmt.Println(string(bytes))
		return nil
	}

	cfg, err := load(args)
	if err != nil {
		return err
	}

	opts := engine.Options{}
	opts.Only, _ = flags.GetStringSlice("only")
	opts.Skip, _ = flags.GetStringSlice("skip")
	opts.AcceptDefaults, _ = flags.GetBool("yes")
	opts.MaxParallel, _ = flags.GetInt("max-parallel")
	opts.LogDir, _ = flags.GetString("log-dir")
	sets, _ := flags.GetStringArray("set")
	opts.Set = map[string]string{}
	for _, kv := range sets {
		k, v, ok := strings.Cut(kv, "=")
		if !ok || k == "" {
			return fmt.Errorf("--set %q: expected KEY=VALUE", kv)
		}
		opts.Set[k] = v
	}

	noTUI, _ := flags.GetBool("no-tui")
	interactive := !noTUI && term.IsTerminal(int(os.Stdout.Fd())) && term.IsTerminal(int(os.Stdin.Fd()))

	var statuses []engine.Status
	var logDir string
	if interactive {
		th, err := loadTheme(flags.Lookup("theme").Value.String())
		if err != nil {
			return err
		}
		opts.Manual = !cfg.Autostart
		if flags.Changed("autostart") {
			autostart, _ := flags.GetBool("autostart")
			opts.Manual = !autostart
		}
		statuses, logDir, err = ui.Run(cfg, opts, th)
		if err != nil {
			return err
		}
		plain.Summary(os.Stdout, statuses, logDir, true)
	} else {
		statuses, logDir, err = plain.Run(cfg, opts)
		if err != nil {
			return err
		}
		fmt.Println()
		plain.Summary(os.Stdout, statuses, logDir, term.IsTerminal(int(os.Stdout.Fd())))
	}

	for _, st := range statuses {
		if (st.State == engine.Failed && !st.AllowFail) || st.State == engine.Blocked || st.State == engine.Cancelled {
			return exitError{code: 1}
		}
	}
	return nil
}

func load(args []string) (*config.Config, error) {
	paths := args
	if len(paths) == 0 {
		var err error
		if paths, err = config.DefaultPaths(); err != nil {
			return nil, err
		}
	}
	return config.Load(paths...)
}

// loadTheme returns a built-in theme by handle, or reads a YAML theme file.
func loadTheme(handle string) (theme.Theme, error) {
	th, err := theme.ThemeForName(handle)
	if err == nil {
		return th, nil
	}
	bytes, err := os.ReadFile(handle)
	if err != nil {
		var msg strings.Builder
		msg.WriteString("The selected theme does not exist. The available themes are:\n\n")
		for _, th := range theme.AvailableThemes {
			fmt.Fprintf(&msg, "%20s %s\n", th.Name, th.Handle)
		}
		return theme.Theme{}, errors.New(msg.String())
	}
	if err := yaml.Unmarshal(bytes, &th); err != nil {
		return theme.Theme{}, fmt.Errorf("could not parse theme file: %w", err)
	}
	return th.WithDefaults(), nil
}

// exitError ends the command with a code, after printing its message if any.
type exitError struct {
	code int
	msg  string
}

func (e exitError) Error() string { return e.msg }

// Execute runs the command line and exits with its status.
func Execute() {
	if err := RootCmd.Execute(); err != nil {
		if exit, ok := errors.AsType[exitError](err); ok {
			if exit.msg != "" {
				fmt.Fprintln(os.Stderr, exit.msg)
			}
			os.Exit(exit.code)
		}
		fmt.Fprintf(os.Stderr, "paner: %v\n", err)
		os.Exit(2)
	}
}

func init() {
	flags := RootCmd.Flags()
	flags.StringSlice("only", nil, "Keeps only these steps, and the steps they need (comma-separated ids).")
	flags.StringSlice("skip", nil, "Skips these steps (comma-separated ids).")
	flags.StringArray("set", nil, "Sets a variable, KEY=VALUE, answering the prompt or var of that name. Repeatable.")
	flags.BoolP("yes", "y", false, "Answers every prompt that has a default with it.")
	flags.BoolP("autostart", "a", false, "Starts every step when the UI opens (default: the configuration's autostart).")
	flags.Bool("no-tui", false, "Prints the output line by line instead of showing the terminal UI.")
	flags.IntP("max-parallel", "j", 0, "Runs at most this many steps at once (default: max_parallel, or the number of CPUs).")
	flags.String("log-dir", "", "Writes the logs here (default: $XDG_STATE_HOME/paner/NAME/TIME).")
	flags.Bool("list-themes", false, "Lists available themes.")
	flags.BoolP("version", "v", false, "Prints the version.")
	flags.String("dump-theme", "", "Prints the YAML version of a builtin theme.")
	flags.StringP("theme", "t", "catppuccin", "Selects a theme, or a YAML theme file.")

	RootCmd.AddCommand(validateCmd, listCmd, promptCmd, statusCmd, setCmd, askpassCmd)
}
