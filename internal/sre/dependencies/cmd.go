package dependencies

import (
	"errors"
	"fmt"
	"net/http"
	"os/exec"
	"time"

	"github.com/project-init/devex/internal/exitcode"
	"github.com/project-init/devex/internal/sre/config"
	"github.com/project-init/devex/internal/sre/dependencies/bsr"
	"github.com/project-init/devex/internal/sre/dependencies/gosync"
	"github.com/project-init/devex/internal/sre/dependencies/goversion"
	"github.com/project-init/devex/internal/sre/dependencies/lookup"
	"github.com/project-init/devex/internal/sre/dependencies/registry"
	"github.com/project-init/devex/internal/sre/dependencies/tfsync"
	"github.com/project-init/devex/internal/ui"
	"github.com/spf13/cobra"
)

const (
	ecosystemGo        = "go"
	ecosystemMise      = "mise"
	ecosystemBuf       = "buf"
	ecosystemRuby      = "ruby"
	ecosystemTerraform = "terraform"
	ecosystemDocker    = "docker"
)

func Command() *cobra.Command {
	depsCmd := &cobra.Command{
		Use:         "dependencies",
		Short:       "Manage dependencies for the repository",
		Annotations: map[string]string{config.OptionalAnnotation: "true"},
	}
	depsCmd.AddCommand(upgradeCommand(), checkCommand())

	return depsCmd
}

func upgradeCommand() *cobra.Command {
	var o upgradeOptions
	cmd := &cobra.Command{
		Use:         "upgrade",
		Annotations: map[string]string{ui.JSONAnnotation: "true"},
		Short:       "Upgrade dependencies, keeping every Go version pin on one version",
		Long: `Upgrade mise tools, Go modules, Buf dependencies, Ruby gems, Terraform versions, and Docker images.

--go moves every Go version pin (mise, go.mod, go.work, Dockerfile golang images, setup-go,
.go-version, .tool-versions, and declared pins) to one version, then upgrades each module's
direct requirements with go get and runs go mod tidy under exactly that toolchain. Indirect
requirements move only as far as the direct ones need. A dependency whose new version needs a
newer Go stays at its current version, with a warning.

--mise bumps every mise tool except Go, and --buf moves the remote plugin versions and git
input tags in buf.gen.yaml, then regenerates. A policy per tool or pin in
.sre/dependencies.yaml caps each at minor or patch, or pins it. A git input whose repository
a go.mod requires follows that module's version instead.

--ruby runs bundle update beside each Gemfile.lock, moving gems within the constraints each
Gemfile sets. It takes no policy.

--terraform rewrites the version of every Terraform or OpenTofu registry module in the tracked
.tf files, and of each required provider when terraform.providers is true, within the policy
per source in .sre/dependencies.yaml. It edits only .tf files and runs no init.

--docker moves the versioned image tags in Dockerfile FROM lines and compose image fields to the
newest tag of the same variant (-slim, -alpine3.x) that a policy per image in
.sre/dependencies.yaml allows. An image never leaves the version its mise tool pins, or its
docker.versions entry. Tags with a digest, no version, or a build arg stay put, and golang images
follow --go.`,
		RunE: func(cmd *cobra.Command, _ []string) error {
			cfg := dependenciesConfig(cmd)
			if o.all {
				if err := o.enable(cfg.Upgrade); err != nil {
					return err
				}
			}
			if !o.goFlag && !o.miseFlag && !o.bufFlag && !o.rubyFlag && !o.terraformFlag && !o.dockerFlag {
				return errors.New("choose at least one of --go, --mise, --buf, --ruby, --terraform, --docker, or --all")
			}
			if o.goVersion != "" && !o.goFlag {
				return exitcode.Newf(exitcode.Usage, "--go-version requires --go")
			}

			u := ui.New(cmd)
			if u.JSON() && !o.dryRun {
				return exitcode.Newf(exitcode.Usage, "--output json prints the upgrade plan; add --dry-run")
			}

			return runUpgrade(cmd.Context(), u, o, cfg, defaultEnvironment(cmd))
		},
	}

	cmd.Flags().BoolVar(&o.goFlag, ecosystemGo, false, "Upgrade Go modules and sync every Go version pin")
	cmd.Flags().BoolVar(&o.miseFlag, ecosystemMise, false, "Upgrade mise tools within their policies; Go stays put unless --go is also set")
	cmd.Flags().BoolVar(&o.bufFlag, ecosystemBuf, false, "Upgrade buf.gen.yaml plugins and inputs within their policies, regenerate, and refresh buf.lock")
	cmd.Flags().BoolVar(&o.rubyFlag, ecosystemRuby, false, "Run bundle update beside each Gemfile.lock")
	cmd.Flags().BoolVar(&o.terraformFlag, ecosystemTerraform, false, "Upgrade registry module versions in .tf files, and providers when terraform.providers is set")
	cmd.Flags().BoolVar(&o.dockerFlag, ecosystemDocker, false, "Upgrade image tags in Dockerfiles and compose files within their policies")
	cmd.Flags().BoolVar(&o.all, "all", false, "Upgrade the ecosystems listed in dependencies.upgrade")
	cmd.Flags().StringVar(&o.goVersion, "go-version", "", "Move Go to this exact release, overriding the target and any existing drift")
	cmd.Flags().BoolVar(&o.dryRun, "dry-run", false, "Plan and verify without writing: print each pin change and command")
	cmd.Flags().BoolVar(&o.dryRun, "show-commands", false, "Same as --dry-run")

	return cmd
}

func checkCommand() *cobra.Command {
	cmd := &cobra.Command{
		Use:         "check",
		Annotations: map[string]string{ui.JSONAnnotation: "true"},
		Short:       "Verify Go version pins and linked buf.gen tags agree, offline",
		Long: `Fail when Go version pins disagree, when a go.mod go directive sits above the
toolchain, when a go.work go directive sits below a module it uses, when the directive
policy in .sre/dependencies.yaml does not hold, or when a buf.gen.yaml git input that
follows a go.mod module sits on another tag or takes a policy. Run it in pull request CI to
catch drift from Dependabot and hand edits.`,
		RunE: func(cmd *cobra.Command, _ []string) error {
			return runCheck(ui.New(cmd), dependenciesConfig(cmd), ".")
		},
	}
	// check always covers Go and linked buf inputs, so --go is accepted but not required.
	cmd.Flags().Bool(ecosystemGo, false, "Check Go version pins (the default)")

	return cmd
}

type upgradeOptions struct {
	goFlag        bool
	miseFlag      bool
	bufFlag       bool
	rubyFlag      bool
	terraformFlag bool
	dockerFlag    bool
	all           bool
	goVersion     string
	dryRun        bool
}

func (o *upgradeOptions) enable(ecosystems []string) error {
	if len(ecosystems) == 0 {
		return exitcode.Newf(exitcode.Config, "--all reads dependencies.upgrade from .sre config, which lists nothing")
	}
	for _, e := range ecosystems {
		switch e {
		case ecosystemGo:
			o.goFlag = true
		case ecosystemMise:
			o.miseFlag = true
		case ecosystemBuf:
			o.bufFlag = true
		case ecosystemRuby:
			o.rubyFlag = true
		case ecosystemTerraform:
			o.terraformFlag = true
		case ecosystemDocker:
			o.dockerFlag = true
		default:
			return fmt.Errorf("dependencies.upgrade lists %q; valid values are go, mise, buf, ruby, terraform, and docker", e)
		}
	}

	return nil
}

func dependenciesConfig(cmd *cobra.Command) config.DependenciesConfiguration {
	if cfg, ok := config.GetConfig(cmd.Context()); ok && cfg != nil {
		return cfg.Dependencies
	}

	return config.DependenciesConfiguration{}
}

// networkTimeout bounds each go.dev, container registry, and Buf registry request and each git
// tag listing, so a hung endpoint fails the run instead of stalling CI.
const networkTimeout = 30 * time.Second

func hasMise() bool {
	_, err := exec.LookPath("mise")

	return err == nil
}

func defaultEnvironment(cmd *cobra.Command) environment {
	// Lookups run concurrently against the same few hosts, and the default transport keeps only
	// two idle connections per host, so every lookup past the second would redial.
	client := &http.Client{Timeout: networkTimeout}
	if transport, ok := http.DefaultTransport.(*http.Transport); ok {
		transport = transport.Clone()
		transport.MaxIdleConnsPerHost = 2 * lookup.Limit
		client.Transport = transport
	}

	images := registry.NewClient(client)

	return environment{
		Root:      ".",
		Run:       gosync.ExecRunner{Stdout: cmd.OutOrStdout(), Stderr: cmd.ErrOrStderr()},
		Resolver:  goversion.Resolver{Client: client},
		Registry:  images,
		Tags:      images,
		Plugins:   bsr.Client{HTTP: client},
		Terraform: tfsync.Client{HTTP: client},
		HasMise:   hasMise(),
	}
}
