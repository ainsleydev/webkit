package infra

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/pkg/errors"
	"github.com/spf13/afero"

	"github.com/ainsleydev/webkit/internal/appdef"
	"github.com/ainsleydev/webkit/pkg/env"
)

// Add at top of file:
const (
	envScopeSecret  = "SECRET"
	envScopeGeneral = "GENERAL"
)

type (
	// tfVars represents the root structure of Terraform variables
	// that will be written to webkit.auto.tfvars.json
	tfVars struct {
		ProjectName         string         `json:"project_name"`
		ProjectTitle        string         `json:"project_title"`
		ProjectDescription  string         `json:"project_description"`
		ProjectRoot         string         `json:"project_root"`
		Environment         string         `json:"environment"`
		GithubConfig        tfGithubConfig `json:"github_config"`
		Apps                []tfApp        `json:"apps"`
		Resources           []tfResource   `json:"resources"`
		Monitors            []tfMonitor    `json:"monitors"`
		DigitalOceanSSHKeys []string       `json:"digitalocean_ssh_keys"`
		HetznerSSHKeys      []string       `json:"hetzner_ssh_keys"`
		SlackBotToken       string         `json:"slack_bot_token"`
		SlackUserToken      string         `json:"slack_user_token"`
		SlackWebhookURL     string         `json:"slack_webhook_url"`
		StatusPageDomain    *string        `json:"status_page_domain,omitempty"`
		StatusPageSlug      *string        `json:"status_page_slug,omitempty"`
		StatusPageTheme     *string        `json:"status_page_theme,omitempty"`
		BrandIconURL        *string        `json:"brand_icon_url,omitempty"`
		BrandPrimaryColor   *string        `json:"brand_primary_color,omitempty"`
	}
	// tfResource represents a resource in Terraform variable format.
	tfResource struct {
		Name             string         `json:"name"`
		PlatformType     string         `json:"platform_type"`
		PlatformProvider string         `json:"platform_provider"`
		Config           map[string]any `json:"config"`
	}
	// tfApp represents an application in Terraform variable format.
	tfApp struct {
		Name             string         `json:"name"`
		PlatformType     string         `json:"platform_type"`
		PlatformProvider string         `json:"platform_provider"`
		AppType          string         `json:"app_type"`
		Path             string         `json:"path"`
		ImageTag         string         `json:"image_tag,omitempty"`
		Config           map[string]any `json:"config"`
		Environment      []tfEnvVar     `json:"env_vars,omitempty"`
		Domains          []tfDomain     `json:"domains,omitempty"`
	}
	// tfDomain represents a domain configuration for Terraform.
	tfDomain struct {
		Name     string `json:"name"`
		Type     string `json:"type"`
		Zone     string `json:"zone,omitempty"`
		Wildcard bool   `json:"wildcard,omitempty"`
	}
	// tfEnvVar represents an environment variable for Terraform
	tfEnvVar struct {
		Key    string `json:"key"`
		Value  any    `json:"value"`
		Source string `json:"source,omitempty"`
		Scope  string `json:"type,omitempty"`
	}
	// tfGithubConfig is used to pull image containers from GH
	// container registry.
	tfGithubConfig struct {
		Owner string `json:"owner"`
		Repo  string `json:"repo"`
	}
	// tfMonitor represents a monitoring configuration for Terraform.
	tfMonitor struct {
		Name          string `json:"name"`
		Type          string `json:"type"` // "http", "http-keyword", "dns", "postgres", "push"
		URL           string `json:"url,omitempty"`
		Method        string `json:"method,omitempty"`
		Domain        string `json:"domain,omitempty"`         // For DNS monitors.
		ResolverType  string `json:"resolver_type,omitempty"`  // For DNS monitors (A, AAAA, etc.).
		Keyword       string `json:"keyword,omitempty"`        // For HTTP-keyword monitors.
		InvertKeyword bool   `json:"invert_keyword,omitempty"` // For HTTP-keyword monitors.
		MaxRedirects  int    `json:"max_redirects,omitempty"`  // For HTTP/HTTP-keyword monitors.
		Interval      int    `json:"interval"`                 // Interval in seconds between checks.
		VariableName  string `json:"variable_name,omitempty"`  // Pre-computed GitHub variable name (e.g., PROD_DB_BACKUP_PING_URL).
	}
)

// tfVarsFromDefinition transforms an appdef.Definition into Terraform variables.
// It should directly map what's defined in /platform/base/variables.tf, if it
// doesn't, then provisioning probably won't work.
func (t *Terraform) tfVarsFromDefinition(ctx context.Context, env env.Environment) (tfVars, error) {
	if t.appDef == nil {
		return tfVars{}, errors.New("definition cannot be nil")
	}

	// Get the current working directory for writing local output files.
	cwd, err := os.Getwd()
	if err != nil {
		return tfVars{}, errors.Wrap(err, "getting current working directory")
	}

	// Use empty SSH keys if using local backend (test mode).
	// In production, these would be populated from actual SSH key names.
	doSSHKeys := []string{"Ainsley - Mac Studio"}
	hetznerSSHKeys := []string{"hello@ainsley.dev"}
	if t.useLocalBackend {
		doSSHKeys = []string{}
		hetznerSSHKeys = []string{}
	}

	return tfVars{
		ProjectName:         t.appDef.Project.Name,
		ProjectTitle:        t.appDef.Project.Title,
		ProjectDescription:  t.appDef.Project.Description,
		ProjectRoot:         cwd,
		Environment:         env.String(),
		Apps:                t.generateApps(ctx, env),
		Resources:           t.generateResources(),
		Monitors:            t.generateMonitors(env),
		DigitalOceanSSHKeys: doSSHKeys,
		HetznerSSHKeys:      hetznerSSHKeys,
		SlackBotToken:       t.env.SlackBotToken,
		SlackUserToken:      t.env.SlackUserToken,
		SlackWebhookURL:     t.env.SlackWebhookURL,
		GithubConfig: tfGithubConfig{
			Owner: t.appDef.Project.Repo.Owner,
			Repo:  t.appDef.Project.Repo.Name,
		},
		StatusPageDomain:  stringPtrOrNil(t.appDef.Monitoring.StatusPage.Domain),
		StatusPageSlug:    stringPtrOrNil(t.appDef.Monitoring.StatusPage.Slug),
		StatusPageTheme:   stringPtrOrNil(t.appDef.Monitoring.StatusPage.Theme),
		BrandIconURL:      stringPtrOrNil(t.appDef.Project.Brand.IconURL),
		BrandPrimaryColor: stringPtrOrNil(t.appDef.Project.Brand.PrimaryColour),
	}, nil
}

// encodeConfigForTerraform prepares configuration maps for Terraform consumption.
//
// This function solves two critical issues with Terraform's type system:
//
//  1. Type Consistency: Terraform requires all elements in a list to have the same type.
//     When some configs are nil and others are {}, Terraform sees incompatible types.
//     Solution: Convert nil configs to empty maps for consistency.
//
//  2. Array Encoding: Terraform's 'any' type has trouble with heterogeneous structures
//     when resources have different config shapes (e.g., one has arrays, another doesn't).
//     The webkit Terraform modules work around this by expecting arrays as JSON strings
//     and using jsondecode() to parse them back.
//
//     Example in platform/terraform/modules/resources/main.tf:
//     allowed_ips_addr = try(jsondecode(var.platform_config.allowed_ips_addr), [])
//
//     This pattern allows all config values to be strings/primitives, avoiding type
//     inference issues across list elements.
//
// Returns an empty map for nil input to ensure type consistency.
func encodeConfigForTerraform(config map[string]any) map[string]any {
	if config == nil {
		return map[string]any{}
	}

	encoded := make(map[string]any, len(config))
	for key, value := range config {
		encoded[key] = encodeConfigValue(value)
	}
	return encoded
}

// encodeConfigValue encodes a single config value for Terraform.
// Arrays/slices are JSON-encoded as strings. Other types pass through unchanged.
func encodeConfigValue(value any) any {
	if value == nil {
		return nil
	}

	// Check if the value is a slice/array (regardless of element type).
	switch v := value.(type) {
	case []any, []string, []int, []float64, []bool:
		// Encode arrays as JSON strings for Terraform's jsondecode().
		jsonBytes, err := json.Marshal(v)
		if err != nil {
			// If marshaling fails, return as-is (shouldn't happen with standard types).
			return value
		}
		return string(jsonBytes)
	default:
		// Primitives (strings, numbers, bools) and other types pass through.
		return value
	}
}

// writeTFVarsFile writes Terraform variables to a JSON file.
// Terraform automatically loads *.auto.tfvars.json files.
func (t *Terraform) writeTFVarsFile(vars tfVars) error {
	data, err := json.MarshalIndent(vars, "", "  ")
	if err != nil {
		return errors.Wrap(err, "failed to marshal tf vars")
	}

	path := filepath.Join(filepath.Join(t.tmpDir, "base"), "webkit.auto.tfvars.json")
	if err = afero.WriteFile(t.fs, path, data, os.ModePerm); err != nil {
		return errors.Wrap(err, "failed to write tf vars file")
	}

	return nil
}

func (t *Terraform) generateResources() []tfResource {
	resources := make([]tfResource, 0, len(t.appDef.Resources))
	for _, res := range t.appDef.Resources {
		resources = append(resources, tfResource{
			Name:             res.Name,
			PlatformType:     res.Type.String(),
			PlatformProvider: res.Provider.String(),
			Config:           encodeConfigForTerraform(res.Config),
		})
	}
	return resources
}

func (t *Terraform) generateApps(ctx context.Context, env env.Environment) []tfApp {
	apps := make([]tfApp, 0, len(t.appDef.Apps))
	for _, app := range t.appDef.Apps {
		tfA := tfApp{
			Name:             app.Name,
			PlatformType:     app.Infra.Type,
			PlatformProvider: app.Infra.Provider.String(),
			AppType:          app.Type.String(),
			Config:           encodeConfigForTerraform(app.Infra.Config),
			Path:             app.Path,
		}

		// Determine the image tag for container-based apps.
		if app.Infra.Type == "container" {
			tfA.ImageTag = t.determineImageTag(ctx, app.Name)
		}

		app.MergeEnvironments(t.appDef.Shared.Env).
			Walk(func(entry appdef.EnvWalkEntry) {
				if entry.Environment != env {
					return
				}
				scope := envScopeSecret
				if entry.Source == appdef.EnvSourceValue {
					scope = envScopeGeneral
				}
				tfA.Environment = append(tfA.Environment, tfEnvVar{
					Key:    entry.Key,
					Value:  entry.Value,
					Source: entry.Source.String(),
					Scope:  scope,
				})
			})

		// Walk iterates over a map, but Terraform compares secrets as an ordered
		// list, so an unstable order would show up as drift.
		slices.SortFunc(tfA.Environment, func(a, b tfEnvVar) int {
			return strings.Compare(a.Key, b.Key)
		})

		for _, domain := range app.Domains {
			tfA.Domains = append(tfA.Domains, tfDomain{
				Name:     domain.Name,
				Type:     strings.ToUpper(domain.Type.String()),
				Zone:     domain.Zone,
				Wildcard: domain.Wildcard,
			})
		}

		apps = append(apps, tfA)
	}
	return apps
}

func (t *Terraform) generateMonitors(e env.Environment) []tfMonitor {
	appDefMonitors := t.appDef.GenerateMonitors()
	monitors := make([]tfMonitor, len(appDefMonitors))

	for i, m := range appDefMonitors {
		tfM := tfMonitor{
			Name:         m.Name,
			Type:         string(m.Type),
			Interval:     m.Interval,
			VariableName: m.VariableName(e.Short()),
		}

		// Push monitors don't have config, skip extraction.
		if m.Config == nil {
			monitors[i] = tfM
			continue
		}

		// Extract config fields based on monitor type.
		// HTTP and HTTP-Keyword fields.
		if url, ok := m.Config.String("url"); ok {
			tfM.URL = url
		}
		if method, ok := m.Config.String("method"); ok {
			tfM.Method = method
		}
		if maxRedirects, ok := m.Config.Int("max_redirects"); ok {
			tfM.MaxRedirects = maxRedirects
		}

		// HTTP-Keyword specific fields.
		if keyword, ok := m.Config.String("keyword"); ok {
			tfM.Keyword = keyword
		}
		if invertKeyword, ok := m.Config.Bool("invert_keyword"); ok {
			tfM.InvertKeyword = invertKeyword
		}

		// DNS fields.
		if domain, ok := m.Config.String("domain"); ok {
			tfM.Domain = domain
		}
		if resolverType, ok := m.Config.String("resolver_type"); ok {
			tfM.ResolverType = resolverType
		}

		// Postgres fields (uses url for connection_string).
		if connectionString, ok := m.Config.String("connection_string"); ok {
			tfM.URL = connectionString
		}

		monitors[i] = tfM
	}

	return monitors
}

func stringPtrOrNil(s string) *string {
	if s == "" {
		return nil
	}
	return &s
}
