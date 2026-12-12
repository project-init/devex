package root

import (
	"context"
	"fmt"
	"io"
	"os"

	"github.com/project-init/devex/internal/analyze"
	"github.com/project-init/devex/internal/contributions"
	"github.com/project-init/devex/internal/discovery"
	"github.com/project-init/devex/internal/exitcode"
	"github.com/project-init/devex/internal/localize"
	"github.com/project-init/devex/internal/sre"
	"github.com/project-init/devex/internal/ui"
	"github.com/project-init/devex/internal/version"
	gommoncmd "github.com/project-init/gommon/pkg/cmd"
	"github.com/spf13/cobra"
)

// Execute runs devex with the process arguments and returns the exit code. It prints any error
// to stderr with its category and code, as classify assigns them. The first Ctrl-C or SIGTERM
// cancels the command's context; a second one terminates the process.
func Execute() int {
	return run(gommoncmd.SetupMainContext(), os.Args[1:], os.Stderr)
}

func run(ctx context.Context, args []string, stderr io.Writer) int {
	var started bool
	rootCmd := newRootCmd(&started)
	rootCmd.SetArgs(args)
	cmd, err := rootCmd.ExecuteContextC(ctx)
	if err == nil {
		return int(exitcode.Success)
	}
	code := classify(ctx, err, started)
	report(stderr, cmd, err, code)
	return int(code)
}

// report prints err to w. A general failure reads "Error: <message>"; any other code names its
// category and number, such as "Error (usage, exit 2): unknown flag: --bogus", and a usage error
// adds where to read the command's usage.
func report(w io.Writer, cmd *cobra.Command, err error, code exitcode.Code) {
	if code == exitcode.Failure {
		_, _ = fmt.Fprintln(w, "Error:", err)
		return
	}
	_, _ = fmt.Fprintf(w, "Error (%s, exit %d): %v\n", code.Label(), code, err)
	switch code {
	case exitcode.Usage:
		if cmd != nil {
			_, _ = fmt.Fprintf(w, "Run '%s --help' for usage.\n", cmd.CommandPath())
		}
	case exitcode.Unavailable:
		_, _ = fmt.Fprintln(w, "A remote service was busy, down, or slow to answer; retrying later may succeed.")
	}
}

func init() {
	// Run every PersistentPreRun from the root down, so the root's flag checks and a tool's
	// config loading both apply.
	cobra.EnableTraverseRunHooks = true
}

// newRootCmd builds the command tree. started is set once the root's PersistentPreRunE runs:
// every error before it comes from Cobra resolving the command line, which classify reports as
// a usage error.
func newRootCmd(started *bool) *cobra.Command {
	rootCmd := &cobra.Command{
		Use:           "devex",
		Short:         "devex is a toolbox CLI for developer experience operations",
		Version:       version.String(),
		SilenceUsage:  true,
		SilenceErrors: true,
		PersistentPreRunE: func(cmd *cobra.Command, args []string) error {
			*started = true
			if err := ui.Validate(cmd); err != nil {
				return exitcode.New(exitcode.Usage, err)
			}
			// Cobra checks required and grouped flags only after every hook; checking them here
			// reports a missing flag before a tool loads its config, and as a usage error.
			if err := cmd.ValidateRequiredFlags(); err != nil {
				return exitcode.New(exitcode.Usage, err)
			}
			return exitcode.New(exitcode.Usage, cmd.ValidateFlagGroups())
		},
	}
	ui.AddFlags(rootCmd)

	rootCmd.AddCommand(versionCmd())
	rootCmd.AddCommand(analyze.Command())
	rootCmd.AddCommand(sre.Command())
	rootCmd.AddCommand(localize.Command())
	rootCmd.AddCommand(contributions.Command())
	rootCmd.AddCommand(discovery.Command())

	return rootCmd
}

func versionCmd() *cobra.Command {
	return &cobra.Command{
		Use:         "version",
		Short:       "Print the devex version",
		Args:        cobra.NoArgs,
		Annotations: map[string]string{ui.JSONAnnotation: "true"},
		RunE: func(cmd *cobra.Command, args []string) error {
			u := ui.New(cmd)
			if u.JSON() {
				return u.WriteJSON(map[string]string{"version": version.String()})
			}
			u.Printf("devex version %s\n", version.String())
			return nil
		},
	}
}
