package analyze

import (
	"github.com/spf13/cobra"
)

// Command builds the top-level `devex analyze` command.
func Command() *cobra.Command {
	return &cobra.Command{
		Use:   "analyze",
		Short: "Analyze code and services",
		// NoArgs rejects an unknown subcommand instead of printing help and exiting 0.
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			return cmd.Help()
		},
	}
}
