// Package peekaping is the API client for the Peekaping Terraform provider,
// which lives in the provider sub-package.
//
// Both are vendored from github.com/tafaust/terraform-provider-peekaping
// (MIT, see LICENSE) at commit 31b0bd2, plus the status page change from
// upstream PR #13. The upstream provider is no longer released, so WebKit
// serves this copy in-process (see internal/infra/provider_server.go)
// instead of installing it from the Terraform Registry.
//
// Changes from upstream:
//   - tag_ids and notification_ids keep the plan/state order when the API
//     returns the same IDs in a different order (upstream issues #12, #21).
//   - push_token keeps its prior value when the API omits it (issue #16).
//   - Debug output goes through tflog instead of stdout.
package peekaping
