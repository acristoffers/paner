package cli

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/acristoffers/paner/internal/config"
	"github.com/acristoffers/paner/internal/ipc"
	"github.com/acristoffers/paner/internal/prompt"
	"github.com/spf13/cobra"
)

// The commands of this file are run by scripts, from inside the steps that
// paner runs: they talk to it over the socket of their environment.

var promptCmd = &cobra.Command{
	Use:   "prompt",
	Short: "Asks the user a question from inside a step",
	Long: "Asks the user a question from inside a step, in the paner window that runs it. " +
		"Outside paner, the question is asked on the terminal. The flags follow gum's.",
}

var confirmCmd = &cobra.Command{
	Use:   "confirm [QUESTION]",
	Short: "Asks a yes/no question: exits 0 for yes, 1 for no",
	Args:  cobra.MaximumNArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		def, _ := cmd.Flags().GetString("default")
		value, ok := config.ParseBool(def)
		if !ok {
			return fmt.Errorf("--default: %q is not a yes/no value", def)
		}
		q := prompt.Question{Type: prompt.Confirm, Default: prompt.No}
		if value {
			q.Default = prompt.Yes
		}
		if len(args) > 0 {
			q.Header = args[0]
		}
		answer, err := ask(q)
		if err != nil {
			return err
		}
		if yes, _ := config.ParseBool(answer); !yes {
			return exitError{code: 1}
		}
		return nil
	},
}

var inputCmd = &cobra.Command{
	Use:   "input",
	Short: "Asks for a line of text, and prints it",
	Args:  cobra.NoArgs,
	RunE: func(cmd *cobra.Command, args []string) error {
		header, _ := cmd.Flags().GetString("header")
		promptText, _ := cmd.Flags().GetString("prompt")
		placeholder, _ := cmd.Flags().GetString("placeholder")
		value, _ := cmd.Flags().GetString("value")
		password, _ := cmd.Flags().GetBool("password")
		if header == "" {
			header = strings.TrimSpace(strings.TrimSuffix(strings.TrimSpace(promptText), ":"))
		}
		if header == "" {
			header = placeholder
		}
		q := prompt.Question{Type: prompt.Input, Header: header, Placeholder: placeholder, Default: value}
		if password {
			q.Type = prompt.Password
		}
		answer, err := ask(q)
		if err != nil {
			return err
		}
		fmt.Println(answer)
		return nil
	},
}

var chooseCmd = &cobra.Command{
	Use:   "choose [OPTION...]",
	Short: "Asks to choose one of the options (or the lines of stdin), and prints it",
	RunE:  runChoice(prompt.Choose),
}

var filterCmd = &cobra.Command{
	Use:   "filter [OPTION...]",
	Short: "Asks to pick one of many options (or the lines of stdin) by typing, and prints it",
	RunE:  runChoice(prompt.Filter),
}

var statusCmd = &cobra.Command{
	Use:   "status",
	Short: "Sets how the step that runs it ends, or a note about it",
}

var noteCmd = &cobra.Command{
	Use:   "note TEXT...",
	Short: "Shows a note next to the step, such as \"requires restart\"",
	RunE:  sendStatus(ipc.KindNote),
}

var skipCmd = &cobra.Command{
	Use:   "skip [REASON...]",
	Short: "Marks the step as skipped when it exits 0",
	RunE:  sendStatus(ipc.KindSkip),
}

var failCmd = &cobra.Command{
	Use:   "fail [REASON...]",
	Short: "Marks the step as failed, with a reason, even when it exits 0",
	RunE:  sendStatus(ipc.KindFail),
}

var setCmd = &cobra.Command{
	Use:   "set KEY=VALUE...",
	Short: "Exports variables to the steps that need the step that runs it",
	Args:  cobra.MinimumNArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		for _, arg := range args {
			key, value, ok := strings.Cut(arg, "=")
			if !ok {
				return fmt.Errorf("%q is not KEY=VALUE", arg)
			}
			resp, err := ipc.Call(ipc.Request{Kind: ipc.KindSet, Key: key, Value: value})
			if errors.Is(err, ipc.ErrNotRunning) {
				return nil
			}
			if err != nil {
				return err
			}
			if resp.Error != "" {
				return errors.New(resp.Error)
			}
		}
		return nil
	},
}

var askpassCmd = &cobra.Command{
	Use:    "askpass [PROMPT]",
	Short:  "Gives sudo the password, asked by paner (SUDO_ASKPASS)",
	Hidden: true,
	RunE: func(cmd *cobra.Command, args []string) error {
		resp, err := ipc.Call(ipc.Request{Kind: ipc.KindAskpass, Text: strings.Join(args, " ")})
		if err != nil {
			return err
		}
		if resp.Cancelled {
			return exitError{code: 1}
		}
		if resp.Error != "" {
			return errors.New(resp.Error)
		}
		_, err = io.WriteString(os.Stdout, resp.Value+"\n")
		return err
	},
}

func init() {
	confirmCmd.Flags().String("default", "yes", "The answer preselected: yes or no.")
	confirmCmd.Flags().Lookup("default").NoOptDefVal = "yes"
	ignore(confirmCmd, "affirmative", "negative", "timeout")

	inputCmd.Flags().String("header", "", "The question.")
	inputCmd.Flags().String("prompt", "", "The question, as gum's prompt.")
	inputCmd.Flags().String("placeholder", "", "Shown while the answer is empty.")
	inputCmd.Flags().String("value", "", "The initial answer.")
	inputCmd.Flags().Bool("password", false, "Hides the answer.")
	ignore(inputCmd, "width", "char-limit", "timeout")

	for _, cmd := range []*cobra.Command{chooseCmd, filterCmd} {
		cmd.Flags().String("header", "", "The question.")
		cmd.Flags().String("selected", "", "The option preselected.")
		cmd.Flags().String("value", "", "The option preselected, as gum filter's initial value.")
		cmd.Flags().String("placeholder", "", "Shown while the filter is empty.")
		ignore(cmd, "height", "limit", "no-limit", "fuzzy", "timeout", "cursor", "width")
	}

	promptCmd.AddCommand(confirmCmd, inputCmd, chooseCmd, filterCmd)
	statusCmd.AddCommand(noteCmd, skipCmd, failCmd)
}

// runChoice runs a choose or filter question: the options are the
// arguments, or the lines of stdin.
func runChoice(typ string) func(*cobra.Command, []string) error {
	return func(cmd *cobra.Command, args []string) error {
		options, err := readOptions(args)
		if err != nil {
			return err
		}
		if len(options) == 0 {
			return errors.New("nothing to choose from")
		}
		header, _ := cmd.Flags().GetString("header")
		selected, _ := cmd.Flags().GetString("selected")
		if value, _ := cmd.Flags().GetString("value"); selected == "" {
			selected = value
		}
		placeholder, _ := cmd.Flags().GetString("placeholder")
		q := prompt.Question{Type: typ, Header: header, Placeholder: placeholder, Options: options}
		for _, o := range options {
			if o == selected {
				q.Default = o
			}
		}
		answer, err := ask(q)
		if err != nil {
			return err
		}
		fmt.Println(answer)
		return nil
	}
}

// sendStatus sends a note, skip or fail to paner. Outside paner, it prints it.
func sendStatus(kind string) func(*cobra.Command, []string) error {
	return func(cmd *cobra.Command, args []string) error {
		text := strings.Join(args, " ")
		resp, err := ipc.Call(ipc.Request{Kind: kind, Text: text})
		if errors.Is(err, ipc.ErrNotRunning) {
			fmt.Fprintf(os.Stderr, "%s: %s\n", kind, text)
			return nil
		}
		if err != nil {
			return err
		}
		if resp.Error != "" {
			return errors.New(resp.Error)
		}
		return nil
	}
}

// ask sends a question to the paner running this step, or asks it on the
// terminal when not running inside paner.
func ask(q prompt.Question) (string, error) {
	resp, err := ipc.Call(ipc.Request{Kind: ipc.KindPrompt, Question: &q})
	if errors.Is(err, ipc.ErrNotRunning) {
		tty, err := os.OpenFile("/dev/tty", os.O_RDWR, 0)
		if err != nil {
			return "", fmt.Errorf("not running inside paner, and no terminal to ask on")
		}
		defer tty.Close()
		answer, err := prompt.AskLine(tty, tty, q)
		if errors.Is(err, prompt.ErrCancelled) {
			return "", exitError{code: 130}
		}
		return answer, err
	}
	if err != nil {
		return "", err
	}
	if resp.Cancelled {
		return "", exitError{code: 130}
	}
	if resp.Error != "" {
		return "", errors.New(resp.Error)
	}
	return resp.Value, nil
}

// readOptions returns the options given as arguments, or read from stdin, one per line.
func readOptions(args []string) ([]string, error) {
	if len(args) > 0 {
		return args, nil
	}
	var options []string
	scanner := bufio.NewScanner(os.Stdin)
	scanner.Buffer(make([]byte, 64*1024), 1024*1024)
	for scanner.Scan() {
		if line := strings.TrimSpace(scanner.Text()); line != "" {
			options = append(options, line)
		}
	}
	return options, scanner.Err()
}

// ignore adds flags that gum takes and paner ignores, so that ported scripts keep working.
func ignore(cmd *cobra.Command, names ...string) {
	for _, name := range names {
		cmd.Flags().String(name, "", "ignored, for compatibility with gum")
		cmd.Flags().Lookup(name).Hidden = true
		cmd.Flags().Lookup(name).NoOptDefVal = "true"
	}
}
