package cicd

import (
	"context"
	"path/filepath"
	"slices"
	"strings"

	"github.com/urfave/cli/v3"

	"github.com/ainsleydev/webkit/internal/appdef"
	"github.com/ainsleydev/webkit/internal/cmdtools"
	"github.com/ainsleydev/webkit/internal/infra"
	"github.com/ainsleydev/webkit/internal/scaffold"
	"github.com/ainsleydev/webkit/internal/state/manifest"
	"github.com/ainsleydev/webkit/internal/templates"
)

var ReleaseCmd = &cli.Command{
	Name:   "release",
	Usage:  "Generate release workflow for apps",
	Action: cmdtools.Wrap(ReleaseWorkflow),
}

// ReleaseWorkflow creates a release workflow for all apps with builds enabled.
func ReleaseWorkflow(_ context.Context, input cmdtools.CommandInput) error {
	appDef := input.AppDef()

	// Filter apps to only include those with builds enabled.
	var appsToRelease []appdef.App
	for _, app := range appDef.Apps {
		// Only include apps that have a Dockerfile and should be released.
		if app.Build.Dockerfile != "" && app.ShouldRelease() {
			appsToRelease = append(appsToRelease, app)
		}
	}

	// If no apps to release, skip generating the workflow.
	if len(appsToRelease) == 0 {
		return nil
	}

	tpl := templates.MustLoadTemplate(filepath.Join(workflowsPath, "release.yaml.tmpl"))
	path := filepath.Join(workflowsPath, "release.yaml")

	data := map[string]any{
		"Apps":             appsToRelease,
		"TerraformVersion": infra.TerraformVersion,
		"ProjectName":      appDef.Project.Name,
		"DeployNeeds":      deployNeeds(appsToRelease),
		"IgnorePaths":      releaseIgnorePaths(appsToRelease),
	}

	// Track all apps as sources for this workflow.
	var trackingOptions []scaffold.Option
	for _, app := range appsToRelease {
		trackingOptions = append(trackingOptions, scaffold.WithTracking(manifest.SourceApp(app.Name)))
	}

	return input.Generator().Template(path, tpl, data, trackingOptions...)
}

// docsDir is the conventional root directory for project documentation.
const docsDir = "docs"

// releaseIgnorePaths returns the paths that don't trigger a release when
// they are all a push changes: agent instructions and root level docs.
//
// Markdown isn't ignored as a whole, because apps can embed or render it.
// The docs directory is left out when an app is built from inside it.
func releaseIgnorePaths(apps []appdef.App) []string {
	paths := []string{
		".claude/**",
		"AGENTS.md",
		"CLAUDE.md",
		"README.md",
		"TODO.md",
	}

	inDocs := func(path string) bool {
		path = filepath.ToSlash(filepath.Clean(path))
		return path == docsDir || strings.HasPrefix(path, docsDir+"/")
	}

	for _, app := range apps {
		if inDocs(app.Path) || inDocs(app.BuildContext()) {
			return paths
		}
	}

	return append(paths, docsDir+"/**")
}

// deployJobName returns the name of the release workflow job that deploys
// the app, or an empty string when the workflow does not deploy it. It must
// stay in step with the deploy job conditions in release.yaml.tmpl.
func deployJobName(app appdef.App) string {
	isDigitalOcean := app.Infra.Provider == appdef.ResourceProviderDigitalOcean
	isHetzner := app.Infra.Provider == appdef.ResourceProviderHetzner

	switch {
	case isDigitalOcean && app.Infra.Type == "container":
		return "deploy-app-" + app.Name
	case (isDigitalOcean || isHetzner) && app.Infra.Type == "vm":
		return "deploy-vm-" + app.Name
	default:
		return ""
	}
}

// deployNeeds maps each released app's name to the deploy jobs it must wait
// for, as declared by its dependsOn field. Apps without dependsOn are
// left out, so they keep deploying in parallel.
//
// A dependency the workflow does not deploy (unknown, not released or with
// no deploy job) is skipped, because there is no job to wait for. Unknown
// names and cycles are reported by `webkit validate`.
func deployNeeds(apps []appdef.App) map[string][]string {
	jobs := make(map[string]string, len(apps))
	for _, app := range apps {
		if job := deployJobName(app); job != "" {
			jobs[app.Name] = job
		}
	}

	needs := make(map[string][]string)
	for _, app := range apps {
		if _, deployed := jobs[app.Name]; !deployed {
			continue
		}
		for _, dep := range app.DependsOn {
			job, deployed := jobs[dep]
			if !deployed || dep == app.Name || slices.Contains(needs[app.Name], job) {
				continue
			}
			needs[app.Name] = append(needs[app.Name], job)
		}
	}

	return needs
}
