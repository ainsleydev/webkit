package appdef

import (
	"fmt"
	"path/filepath"
	"strings"

	"github.com/ainsleydev/webkit/pkg/util/ptr"
)

type (
	// App represents a single application within the webkit project.
	// Each app has its own build configuration, infrastructure requirements,
	// environment variables, and deployment settings. Apps can be of different
	// types (Payload CMS, SvelteKit, GoLang) and are deployed independently.
	App struct {
		Name             string      `json:"name" validate:"required,lowercase,alphanumdash" description:"Unique identifier for the app (lowercase, hyphenated)"`
		Title            string      `json:"title" validate:"required" description:"Human-readable app name for display purposes"`
		Type             AppType     `json:"type" validate:"required,oneof=svelte-kit golang payload" description:"Application type (payload, svelte-kit, golang)"`
		Description      string      `json:"description,omitempty" validate:"omitempty,max=200" description:"Brief description of the app's purpose and functionality"`
		Path             string      `json:"path" validate:"required" description:"Relative file path to the app's source code directory"`
		Language         string      `json:"language,omitempty" validate:"omitempty,oneof=go js" enum:"go,js" description:"Toolchain language for CI setup (auto-populated from type if not set)"`
		Build            Build       `json:"build" description:"Build configuration for Docker containerisation"`
		Infra            Infra       `json:"infra" validate:"required" description:"Infrastructure and deployment configuration"`
		Env              Environment `json:"env" description:"Environment variables specific to this app"`
		Monitoring       *bool       `json:"monitoring,omitempty" description:"Whether to enable uptime monitoring for this app (defaults to true)"`
		UsesNPM          *bool       `json:"usesNPM" description:"Whether this app should be included in the pnpm workspace (auto-detected if not set)"`
		TerraformManaged *bool       `json:"terraformManaged,omitempty" description:"Whether this app's infrastructure is managed by Terraform (defaults to true)"`
		Domains          []Domain    `json:"domains,omitzero" description:"Domain configurations for accessing this app"`
		DependsOn        []string    `json:"dependsOn,omitempty" description:"Names of apps this app depends on. They deploy first, and this app deploys only once they succeed (defaults to none, so apps deploy in parallel)"`
		Toolset
	}
	// Build defines Docker build configuration for containerised applications.
	// These settings control how the app is built and exposed in container environments.
	Build struct {
		Context         string `json:"context,omitempty" description:"Docker build context path relative to project root (defaults to app path)"`
		Dockerfile      string `json:"dockerfile" description:"Path to the Dockerfile relative to project root"`
		Port            int    `json:"port,omitempty" validate:"omitempty,min=1,max=65535" description:"Port number the app listens on inside the container"`
		Release         *bool  `json:"release,omitempty" description:"Whether to build and release this app in CI/CD (defaults to true)"`
		HealthCheckPath string `json:"health_check_path,omitempty" description:"Path for health check endpoint (defaults to /)"`
	}
	// Infra defines infrastructure and deployment configuration for an app.
	// This includes the cloud provider, deployment type (VM, container, etc.),
	// and provider-specific configuration options.
	Infra struct {
		Provider ResourceProvider `json:"provider" validate:"required" description:"Cloud infrastructure provider (digitalocean, backblaze)"`
		Type     string           `json:"type" validate:"required" description:"Infrastructure type (vm, app, container, function)"`
		Config   Config           `json:"config" description:"Provider-specific infrastructure configuration options"`
	}
	// Domain represents a domain name configuration for accessing an app.
	// Domains can be primary, aliases, or unmanaged depending on your DNS setup.
	Domain struct {
		Name     string     `json:"name" validate:"required" description:"Domain name without protocol (e.g., 'example.com' or 'api.example.com')"`
		Type     DomainType `json:"type" validate:"omitempty,oneof=primary alias unmanaged" description:"Domain type (primary, alias, unmanaged)"`
		Zone     string     `json:"zone,omitempty" description:"DNS zone for the domain if different from default"`
		Wildcard bool       `json:"wildcard,omitempty" description:"Whether this is a wildcard domain (e.g., '*.example.com')"`
	}
)

// AppType defines the type of application being run.
type AppType string

// AppType constants.
const (
	AppTypeSvelteKit AppType = "svelte-kit"
	AppTypeGoLang    AppType = "golang"
	AppTypePayload   AppType = "payload"
)

// String implements fmt.Stringer on the AppType.
func (a AppType) String() string {
	return string(a)
}

// appTypeToLanguages maps application types to their language ecosystem.
var appTypeToLanguages = map[AppType]string{
	AppTypeGoLang:    "go",
	AppTypeSvelteKit: "js",
	AppTypePayload:   "js",
}

// DomainType defines the type of domain that should be provisioned.
type DomainType string

// DomainType constants.
const (
	DomainTypePrimary   DomainType = "primary"
	DomainTypeAlias     DomainType = "alias"
	DomainTypeUnmanaged DomainType = "unmanaged"
)

// String implements fmt.Stringer on the DomainType.
func (d DomainType) String() string {
	return string(d)
}

// Normalise converts the domain type to lowercase for consistent internal comparisons.
func (d DomainType) Normalise() DomainType {
	return DomainType(strings.ToLower(string(d)))
}

// MergeEnvironments merges the shared env with the apps,
// with the app specific variables taking precedence.
func (a *App) MergeEnvironments(shared Environment) Environment {
	return mergeEnvironments(shared, a.Env)
}

// ShouldUseNPM returns whether this app should be included in
// pnpm workspace. It checks the UsesNPM field first, and if
// not set, defaults based on Language.
func (a *App) ShouldUseNPM() bool {
	if a.UsesNPM != nil {
		return *a.UsesNPM
	}
	return a.Language == "js"
}

// nameAndPath returns the app's name and path, satisfying the pathItem interface.
func (a App) nameAndPath() (string, string) { return a.Name, a.Path }

// IsTerraformManaged returns whether this app should be managed by Terraform.
// It defaults to true when the field is nil or explicitly set to true.
func (a *App) IsTerraformManaged() bool {
	if a.TerraformManaged == nil {
		return true
	}
	return *a.TerraformManaged
}

// IsMonitoringEnabled returns whether monitoring is enabled for this app.
// It defaults to true when the field is nil or explicitly set to true.
func (a *App) IsMonitoringEnabled() bool {
	return a.Monitoring == nil || *a.Monitoring
}

// ShouldRelease returns whether this app should be built and released in CI/CD.
// It defaults to true when the field is nil or explicitly set to true.
func (a *App) ShouldRelease() bool {
	if a.Build.Release == nil {
		return true
	}
	return *a.Build.Release
}

// PrimaryDomain returns the primary domain for this app.
// It first looks for a domain with type "primary" in the Domains array.
// If no primary domain is found, it returns the first domain in the array.
// If the Domains array is empty, it returns an empty string.
func (a *App) PrimaryDomain() string {
	// First try to find a primary domain
	for _, domain := range a.Domains {
		if domain.Type == DomainTypePrimary {
			return domain.Name
		}
	}
	// Fallback to first domain if exists
	if len(a.Domains) > 0 {
		return a.Domains[0].Name
	}
	return ""
}

// PrimaryDomainURL returns the full HTTPS URL for the primary domain.
// If the app has no primary domain, it returns an empty string.
func (a *App) PrimaryDomainURL() string {
	domain := a.PrimaryDomain()
	if domain == "" {
		return ""
	}
	return fmt.Sprintf("https://%s", domain)
}

func (a *App) applyDefaults() error {
	// Auto-populate Language from Type if not explicitly set.
	if a.Language == "" {
		a.Language = appTypeToLanguages[a.Type]
	}

	a.Toolset.initDefaults()

	// Get default Commands for this app type
	defaults, hasDefaults := defaultCommands[a.Type]
	if !hasDefaults {
		return fmt.Errorf("no default Commands defined for app type %q", a.Type)
	}

	for _, cmd := range Commands {
		// Skip if user has explicitly configured this command.
		if _, exists := a.Commands.Get(cmd); exists {
			continue
		}

		// Apply default command if available.
		if defaultCmd, ok := defaults[cmd]; ok {
			a.Commands.Set(cmd, CommandSpec{
				Cmd: defaultCmd,
			})
		}
	}

	// Apply default tools for this app type.
	if toolDefaults, hasToolDefaults := defaultTools[a.Type]; hasToolDefaults {
		for toolName, toolDef := range toolDefaults {
			// Skip if user has explicitly configured this tool.
			if _, exists := a.Tools[toolName]; exists {
				continue
			}

			// Apply default tool from registry.
			a.Tools[toolName] = toolDef
		}
	}

	if a.Build.Dockerfile == "" {
		a.Build.Dockerfile = "Dockerfile"
	}

	// Default build context to app path if not specified.
	if a.Build.Context == "" {
		a.Build.Context = a.Path
	}

	// Clean the context path.
	if a.Build.Context != "" {
		a.Build.Context = filepath.Clean(a.Build.Context)
	}

	if a.Build.Port == 0 {
		a.Build.Port = a.defaultPort()
	}

	if a.Build.HealthCheckPath == "" {
		a.Build.HealthCheckPath = "/"
	}

	if a.Path != "" {
		a.Path = filepath.Clean(a.Path)
	}

	// Apply monitoring default only if not explicitly set.
	if a.Monitoring == nil {
		a.Monitoring = ptr.BoolPtr(true)
	}

	// Normalise domain types to lowercase for consistent internal comparisons.
	// DigitalOcean may return uppercase (PRIMARY, ALIAS) which needs to match
	// our lowercase constants.
	for i := range a.Domains {
		a.Domains[i].Type = a.Domains[i].Type.Normalise()
	}

	return nil
}

// defaultPort returns the default port for the app based on its type.
// - Payload CMS: 3000
// - SvelteKit: 3001
// - GoLang: 8080
func (a *App) defaultPort() int {
	switch a.Type {
	case AppTypePayload:
		return 3000
	case AppTypeSvelteKit:
		return 3001
	case AppTypeGoLang:
		return 8080
	default:
		return 3000
	}
}

// BuildContext returns the Docker build context for this app.
// Returns the explicit context if set, otherwise defaults to the app's path.
func (a *App) BuildContext() string {
	if a.Build.Context != "" {
		return a.Build.Context
	}
	return a.Path
}

// GenerateMaintenanceMonitor creates a push monitor for an app's server maintenance workflow.
// It only generates a monitor if the app is deployed on a VM (infra type "vm") and monitoring is enabled.
// The monitor name follows the format: "{ProjectTitle} - {AppTitle} Maintenance".
// This creates a heartbeat monitor that can be pinged by CI/CD maintenance workflows.
func (a *App) GenerateMaintenanceMonitor(projectTitle string) *Monitor {
	if !a.IsMonitoringEnabled() || a.Infra.Type != "vm" {
		return nil
	}

	return &Monitor{
		Name: fmt.Sprintf("%s - %s Maintenance", projectTitle, a.Title),
		Type: MonitorTypePush,
	}
}
