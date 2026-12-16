package appdef

import (
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"unicode"

	"github.com/go-playground/validator/v10"
	"github.com/spf13/afero"
)

// validate is the singleton validator instance with custom validators registered.
var validate *validator.Validate

func init() {
	validate = validator.New()

	// Register custom validators
	_ = validate.RegisterValidation("lowercase", validateLowercase)
	_ = validate.RegisterValidation("alphanumdash", validateAlphanumDash)
}

// Validate performs comprehensive validation on the Definition,
// collecting all errors before returning. Returns nil if validation passes.
func (d *Definition) Validate(fs afero.Fs) []error {
	var errs []error

	// Struct validation with go-playground/validator
	errs = append(errs, validateStruct(d)...)

	// Business logic validation
	errs = append(errs, d.validateDomains()...)
	errs = append(errs, validatePaths(fs, "app", d.Apps)...)
	errs = append(errs, validatePaths(fs, "utility", d.Utilities)...)
	errs = append(errs, d.validateUniqueNames()...)
	errs = append(errs, d.validateTerraformManagedVMs()...)
	errs = append(errs, d.validateEnvReferences()...)
	errs = append(errs, d.validateMonitors()...)
	errs = append(errs, d.validateDependsOn()...)

	// Return nil if no errors
	if len(errs) == 0 {
		return nil
	}

	return errs
}

// validateStruct validates a Definition struct using go-playground/validator.
func validateStruct(def *Definition) []error {
	err := validate.Struct(def)
	if err == nil {
		return nil
	}

	// Convert validator errors to []error
	var errs []error
	var validationErrs validator.ValidationErrors
	if errors.As(err, &validationErrs) {
		for _, e := range validationErrs {
			errs = append(errs, fmt.Errorf("%s: validation failed on '%s' tag", e.Field(), e.Tag()))
		}
	}

	return errs
}

// validateLowercase checks if a string contains only lowercase characters.
func validateLowercase(fl validator.FieldLevel) bool {
	value := fl.Field().String()
	for _, r := range value {
		if unicode.IsUpper(r) {
			return false
		}
	}
	return true
}

// validateAlphanumDash validates that a string matches the pattern ^[a-z][a-z0-9-]*$
// (starts with a  lowercase letter, followed by lowercase letters, numbers, or hyphens).
func validateAlphanumDash(fl validator.FieldLevel) bool {
	value := fl.Field().String()
	matched, _ := regexp.MatchString(`^[a-z][a-z0-9-]*$`, value)
	return matched
}

// validateDomains ensures that domain names do not contain protocol prefixes.
func (d *Definition) validateDomains() []error {
	var errs []error

	for _, app := range d.Apps {
		for _, domain := range app.Domains {
			if strings.Contains(domain.Name, "://") {
				errs = append(errs, fmt.Errorf(
					"app %q: domain %q should not contain protocol prefix (e.g., 'https://')",
					app.Name,
					domain.Name,
				))
			}
		}
	}

	return errs
}

// pathItem is implemented by types that expose a name and path for validation.
type pathItem interface {
	nameAndPath() (string, string)
}

// validatePaths ensures that a set of named paths exist on the filesystem.
// kind is used in error messages (e.g. "app" or "utility").
func validatePaths[T pathItem](fs afero.Fs, kind string, items []T) []error {
	var errs []error

	for _, item := range items {
		name, path := item.nameAndPath()
		if path == "" {
			continue
		}

		exists, err := afero.DirExists(fs, path)
		if err != nil {
			errs = append(errs, fmt.Errorf("%s %q: error checking path %q: %w", kind, name, path, err))
			continue
		}

		if !exists {
			errs = append(errs, fmt.Errorf("%s %q: path %q does not exist", kind, name, path))
		}
	}

	return errs
}

// validateTerraformManagedVMs ensures that terraform-managed VM apps
// have at least one domain configured.
func (d *Definition) validateTerraformManagedVMs() []error {
	var errs []error

	for _, app := range d.Apps {
		// Check if this is a terraform-managed VM/app
		if app.IsTerraformManaged() && (app.Infra.Type == "vm" || app.Infra.Type == "app") {
			if len(app.Domains) == 0 {
				errs = append(errs, fmt.Errorf(
					"app %q: terraform-managed VM/app must have at least one domain configured",
					app.Name,
				))
			}
		}
	}

	return errs
}

// validateEnvReferences ensures that all environment variable resource
// references point to valid resources and outputs.
func (d *Definition) validateEnvReferences() []error {
	var errs []error

	// Build a map of resource names to their types for quick lookup.
	resourceMap := make(map[string]ResourceType)
	for _, res := range d.Resources {
		resourceMap[res.Name] = res.Type
	}

	// Validate shared env references.
	errs = append(errs, d.validateEnvVarReferences("shared", d.Shared.Env, resourceMap)...)

	// Validate each app's env references.å
	for _, app := range d.Apps {
		errs = append(errs, d.validateEnvVarReferences(
			fmt.Sprintf("app %q", app.Name),
			app.Env,
			resourceMap,
		)...)
	}

	return errs
}

// validateEnvVarReferences validates environment variable references for a
// given context (shared or app-specific).
func (d *Definition) validateEnvVarReferences(
	context string,
	env Environment,
	resourceMap map[string]ResourceType,
) []error {
	var errs []error

	// Walk through all env vars
	err := env.WalkE(func(entry EnvWalkEntry) error {
		// Only validate resource references
		if entry.Source != EnvSourceResource {
			return nil
		}

		// Parse the resource reference
		resourceName, outputName, ok := ParseResourceReference(entry.Value)
		if !ok {
			errs = append(errs, fmt.Errorf(
				"%s: env var %q in %s has invalid resource reference format %q (expected 'resource_name.output_name')",
				context,
				entry.Key,
				entry.Environment,
				entry.Value,
			))
			return nil
		}

		// Check if resource exists
		resourceType, exists := resourceMap[resourceName]
		if !exists {
			errs = append(errs, fmt.Errorf(
				"%s: env var %q in %s references non-existent resource %q",
				context,
				entry.Key,
				entry.Environment,
				resourceName,
			))
			return nil
		}

		// Check if output is valid for this resource type
		validOutputs := resourceType.Outputs()
		if validOutputs != nil {
			outputValid := false
			for _, validOutput := range validOutputs {
				if outputName == validOutput {
					outputValid = true
					break
				}
			}

			if !outputValid {
				errs = append(errs, fmt.Errorf(
					"%s: env var %q in %s references invalid output %q for resource %q (type: %s). Valid outputs: %v",
					context,
					entry.Key,
					entry.Environment,
					outputName,
					resourceName,
					resourceType,
					validOutputs,
				))
			}
		}

		return nil
	})
	if err != nil {
		errs = append(errs, fmt.Errorf("walking env variables: %w", err))
	}

	return errs
}

// validateUniqueNames ensures that all app and utility names are unique within
// the definition, preventing ambiguity and duplicate CI job generation.
func (d *Definition) validateUniqueNames() []error {
	var errs []error

	appNames := make(map[string]struct{})
	for _, app := range d.Apps {
		if app.Name == "" {
			continue
		}
		appNames[app.Name] = struct{}{}
	}

	utilNames := make(map[string]struct{})
	for _, util := range d.Utilities {
		if util.Name == "" {
			continue
		}
		if _, exists := appNames[util.Name]; exists {
			errs = append(errs, fmt.Errorf("utility %q: name conflicts with existing app", util.Name))
			continue
		}
		if _, exists := utilNames[util.Name]; exists {
			errs = append(errs, fmt.Errorf("utility %q: name conflicts with existing utility", util.Name))
			continue
		}
		utilNames[util.Name] = struct{}{}
	}

	return errs
}

// validateMonitors ensures that all custom monitors have valid configuration.
func (d *Definition) validateMonitors() []error {
	var errs []error

	for i, monitor := range d.Monitoring.Custom {
		if err := monitor.ValidateConfig(); err != nil {
			errs = append(errs, fmt.Errorf(
				"custom monitor[%d] %q: %w",
				i,
				monitor.Name,
				err,
			))
		}
	}

	return errs
}

// validateDependsOn ensures that every dependsOn entry names another app
// and that the dependencies have no cycles. A cycle would produce a release
// workflow that GitHub Actions refuses to run.
func (d *Definition) validateDependsOn() []error {
	var errs []error

	apps := make(map[string]App, len(d.Apps))
	for _, app := range d.Apps {
		apps[app.Name] = app
	}

	for _, app := range d.Apps {
		for _, dep := range app.DependsOn {
			if dep == app.Name {
				errs = append(errs, fmt.Errorf("app %q: dependsOn cannot reference itself", app.Name))
				continue
			}
			if _, exists := apps[dep]; !exists {
				errs = append(errs, fmt.Errorf("app %q: dependsOn references non-existent app %q", app.Name, dep))
			}
		}
	}

	const (
		unvisited = iota
		visiting
		visited
	)

	state := make(map[string]int, len(apps))
	var path []string

	var visit func(name string)
	visit = func(name string) {
		state[name] = visiting
		path = append(path, name)

		for _, dep := range apps[name].DependsOn {
			if _, exists := apps[dep]; !exists || dep == name {
				continue // Reported above.
			}
			switch state[dep] {
			case visiting:
				cycle := append(slices.Clone(path[slices.Index(path, dep):]), dep)
				errs = append(errs, fmt.Errorf("dependsOn has a cycle: %s", strings.Join(cycle, " -> ")))
			case unvisited:
				visit(dep)
			}
		}

		path = path[:len(path)-1]
		state[name] = visited
	}

	for _, app := range d.Apps {
		if state[app.Name] == unvisited {
			visit(app.Name)
		}
	}

	return errs
}
