package config

type ReleaseConfiguration struct {
	AllowMajorVersionBump *bool `yaml:"allowMajorVersionBump"`
	// RepoWide set to false turns off repo-wide releases, so every release names --module or
	// --changed. Unset means on.
	RepoWide *bool `yaml:"repoWide"`
	// Modules holds per-module settings, keyed by the module's path under modules/, such as aws/s3.
	Modules map[string]ReleaseModuleConfiguration `yaml:"modules"`
}

// ReleaseModuleConfiguration configures one module under modules/<provider>/<name>.
type ReleaseModuleConfiguration struct {
	// Baseline is the version a module with no <module>-v* tag yet releases from, such as 0.5.0
	// for a module imported from a repository that already published 0.5.0.
	Baseline string `yaml:"baseline"`
}

// RepoWideEnabled reports whether a run without --module or --changed may release the whole
// repository.
func (c ReleaseConfiguration) RepoWideEnabled() bool {
	return c.RepoWide == nil || *c.RepoWide
}
