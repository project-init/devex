package config

type DependenciesConfiguration struct {
	// Upgrade lists the ecosystems `upgrade --all` runs: mise, go, buf, ruby, terraform, and docker.
	Upgrade []string `yaml:"upgrade"`
	// Go configures how a Go upgrade keeps the repository's version pins in sync.
	Go GoDependenciesConfiguration `yaml:"go"`
	// Mise configures how far each mise tool may move, keyed as the mise config writes it.
	Mise PolicyConfiguration `yaml:"mise"`
	// Buf configures how far each buf.gen.yaml pin may move, keyed by remote plugin name
	// without a version, or by git_repo URL.
	Buf PolicyConfiguration `yaml:"buf"`
	// Terraform configures how an upgrade moves the versions .tf files pin.
	Terraform TerraformDependenciesConfiguration `yaml:"terraform"`
	// Docker configures how an upgrade moves the image tags Dockerfiles and compose files pin.
	Docker DockerDependenciesConfiguration `yaml:"docker"`
}

type PolicyConfiguration struct {
	// Policies maps each entry to latest, minor, patch, or pin. Unlisted entries use latest.
	Policies map[string]string `yaml:"policies"`
}

type GoDependenciesConfiguration struct {
	// Target selects the upgrade version: patch (latest patch of the current minor) or latest.
	Target string `yaml:"target"`
	// Directive sets how the go directives in go.mod and go.work follow the toolchain: none,
	// minor, or exact.
	Directive string `yaml:"directive"`
	// Images lists the container images that carry the Go toolchain.
	Images []string `yaml:"images"`
	// Exclude lists globs skipped during pin discovery, on top of .gitignore.
	Exclude []string `yaml:"exclude"`
	// Pins declares version locations the built-in finders cannot recognize.
	Pins []GoPinConfiguration `yaml:"pins"`
}

type GoPinConfiguration struct {
	// Files lists the globs this pin applies to.
	Files []string `yaml:"files"`
	// Pattern is a regular expression whose "version" named group captures the version.
	Pattern string `yaml:"pattern"`
}

type TerraformDependenciesConfiguration struct {
	// Policies maps each registry source, as a .tf file writes it, to latest, minor, patch, or
	// pin. Unlisted sources use latest.
	Policies map[string]string `yaml:"policies"`
	// Providers also upgrades the versions in required_providers. It defaults to false.
	Providers bool `yaml:"providers"`
	// Constraint is "~>" (the default), which writes an exact version as a ~> constraint, or
	// "keep", which leaves an exact version exact.
	Constraint string `yaml:"constraint"`
	// Exclude lists globs skipped during discovery, on top of .gitignore.
	Exclude []string `yaml:"exclude"`
	// Registry is "terraform" (the default), which asks registry.terraform.io first, "opentofu",
	// which asks registry.opentofu.org first, or "both", which merges the versions of each. A
	// source that names a host asks only that host.
	Registry string `yaml:"registry"`
}

type DockerDependenciesConfiguration struct {
	// Policies maps each image, as a Dockerfile or compose file writes it without its tag, to
	// latest, minor, patch, or pin. An image matches by its last path segment unless the key
	// contains a slash. Unlisted images use latest.
	Policies map[string]string `yaml:"policies"`
	// Versions caps an image at a version, such as postgres: "18", which holds it on major 18.
	// It overrides the version of the mise tool that shares the image's name.
	Versions map[string]string `yaml:"versions"`
	// Exclude lists globs skipped during discovery, on top of .gitignore.
	Exclude []string `yaml:"exclude"`
}
