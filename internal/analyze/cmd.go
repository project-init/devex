package analyze

import (
	"context"
	"fmt"
	"strings"

	"github.com/project-init/devex/internal/analyze/analyzer"
	"github.com/project-init/devex/internal/analyze/api"
	"github.com/project-init/devex/internal/analyze/correctness"
	"github.com/project-init/devex/internal/analyze/db"
	"github.com/project-init/devex/internal/analyze/infrastructure"
	"github.com/project-init/devex/internal/analyze/security"
	"github.com/project-init/devex/internal/analyze/ux"
	"github.com/project-init/devex/internal/ui"
	"github.com/spf13/cobra"
)

// allFlag runs every analyzer under a group without asking.
const allFlag = "all"

// Command builds the top-level `devex analyze` command and a command for each analyzer.
func Command() *cobra.Command {
	var listAnalyzers bool
	cmd := &cobra.Command{
		Use:   "analyze",
		Short: "Analyze code and services",
		Long: "Analyze code and services. Each analyzer writes a report to stdout as JSON, for agents to read; " +
			"pass --output text for text.",
		// NoArgs rejects an unknown subcommand instead of printing help and exiting 0.
		Args:        cobra.NoArgs,
		Annotations: map[string]string{ui.JSONDefaultAnnotation: "true"},
		RunE: func(cmd *cobra.Command, args []string) error {
			if listAnalyzers {
				return renderListing(ui.New(cmd), list(analyzers()))
			}
			return cmd.Help()
		},
	}
	flags := &scopeFlags{}
	cmd.PersistentFlags().StringVar(&flags.path, pathFlag, ".", "checkout to analyze")
	cmd.PersistentFlags().StringVar(&flags.base, baseFlag, "", "report only on files changed since this commit (read from the checkout's git history, offline)")
	cmd.PersistentFlags().StringSliceVar(&flags.files, filesFlag, nil, "report only on these files, relative to --path; cannot be combined with --base")
	cmd.Flags().BoolVar(&listAnalyzers, listFlag, false, "list every analyzer group and leaf, with aliases, without running any")
	for _, spec := range analyzers() {
		cmd.AddCommand(build(spec, flags))
	}
	return cmd
}

func analyzers() []analyzer.Spec {
	return []analyzer.Spec{
		api.Spec(),
		correctness.Spec(),
		db.Spec(),
		infrastructure.Spec(),
		security.Spec(),
		ux.Spec(),
	}
}

// build turns spec into a command. A leaf runs its analyzer; a group runs every analyzer under
// it once the user confirms the plan or passes --all. Both render JSON unless --output text is
// passed.
func build(spec analyzer.Spec, flags *scopeFlags) *cobra.Command {
	cmd := &cobra.Command{
		Use:         spec.Use,
		Aliases:     spec.Aliases,
		Short:       spec.Short,
		Args:        cobra.NoArgs,
		Annotations: map[string]string{ui.JSONDefaultAnnotation: "true"},
	}
	if spec.Run != nil {
		cmd.RunE = func(cmd *cobra.Command, args []string) error {
			scope, err := flags.resolve(cmd.Context())
			if err != nil {
				return err
			}
			report, err := run(cmd.Context(), cmd.CommandPath(), scope, spec.Run)
			if err != nil {
				return err
			}
			return renderReport(ui.New(cmd), report)
		}
		return cmd
	}

	for _, child := range spec.Children {
		cmd.AddCommand(build(child, flags))
	}
	var all bool
	cmd.Flags().BoolVar(&all, allFlag, false, "run every analyzer under this command without asking")
	cmd.Long = spec.Short + ". Runs every analyzer below after you confirm the plan; --all skips the question."
	cmd.RunE = func(cmd *cobra.Command, args []string) error {
		return runAll(cmd, spec, flags, all)
	}
	return cmd
}

// leaf is one analyzer under a group, named by its path below the group, such as "s3".
type leaf struct {
	name string
	run  func(context.Context, analyzer.Scope) (*analyzer.Report, error)
}

func leaves(spec analyzer.Spec, prefix string) []leaf {
	name := strings.TrimSpace(prefix + " " + spec.Use)
	if spec.Run != nil {
		return []leaf{{name: name, run: spec.Run}}
	}
	var out []leaf
	for _, child := range spec.Children {
		out = append(out, leaves(child, name)...)
	}
	return out
}

// runAll runs every analyzer under the group spec, in order, and renders their reports together.
func runAll(cmd *cobra.Command, spec analyzer.Spec, flags *scopeFlags, all bool) error {
	var plan []leaf
	for _, child := range spec.Children {
		plan = append(plan, leaves(child, "")...)
	}
	names := make([]string, 0, len(plan))
	for _, l := range plan {
		names = append(names, l.name)
	}

	u := ui.New(cmd)
	if err := confirmPlan(cmd.Context(), u, cmd.CommandPath(), names, all); err != nil {
		return err
	}
	scope, err := flags.resolve(cmd.Context())
	if err != nil {
		return err
	}
	reports := make([]*analyzer.Report, 0, len(plan))
	for _, l := range plan {
		report, err := run(cmd.Context(), cmd.CommandPath()+" "+l.name, scope, l.run)
		if err != nil {
			return err
		}
		reports = append(reports, report)
	}
	return renderReports(u, reports)
}

// confirmPlan asks before running every analyzer under path. --all or --yes answers; without a
// terminal and without either, it fails naming --all.
func confirmPlan(ctx context.Context, u *ui.UI, path string, names []string, all bool) error {
	plan := fmt.Sprintf("every analyzer under %s: %s", path, strings.Join(names, ", "))
	if all || u.Yes() {
		u.Status("Running %s", plan)
		return nil
	}
	if !u.Interactive() {
		return &ui.MissingFlagError{Flag: allFlag}
	}
	confirmed, err := u.Confirm(ctx, "Run "+plan+"?")
	if err != nil {
		return err
	}
	if !confirmed {
		return ui.ErrAborted
	}
	return nil
}

// run runs one analyzer and stamps its report with the command that produced it.
func run(ctx context.Context, name string, scope analyzer.Scope, analyze func(context.Context, analyzer.Scope) (*analyzer.Report, error)) (*analyzer.Report, error) {
	report, err := analyze(ctx, scope)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", name, err)
	}
	if report == nil {
		report = &analyzer.Report{}
	}
	report.Analyzer = name
	if report.Findings == nil {
		// An empty list, not null, so a reader can always iterate findings.
		report.Findings = []analyzer.Finding{}
	}
	return report, nil
}
