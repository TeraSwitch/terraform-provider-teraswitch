# Changelog

All notable changes to this project will be documented in this file.

The format is based on [Keep a Changelog](https://keepachangelog.com/en/1.0.0/),
and this project adheres to [Semantic Versioning](https://semver.org/spec/v2.0.0.html).

## [Unreleased]

### Fixed

- **`teraswitch_metal`**: every in-place update (power state, display name, tags) ended
  with `Provider returned invalid result object after apply`, because `ip_addresses` was
  left unknown. The change itself was made on the server, so the next apply showed no
  changes. Updates now finish cleanly.
- **`teraswitch_metal`**: creating a server without `wait_for_ready = true` (the default)
  ended with the same error after the server had been ordered, and left the resource
  tainted. The create no longer errors or taints. `ip_addresses` is null until the API
  reports addresses, so a reference to an address in the same apply still needs
  `wait_for_ready = true`.
- **`teraswitch_metal`**: creating a server with `project_id` set only on the provider
  ended with `Provider returned invalid result object after apply` (or, with
  `wait_for_ready = true`, `Provider produced inconsistent result after apply`) after the
  server had been ordered, and left the resource tainted. An imported server whose block
  left `project_id` out showed a change on every plan. When the block leaves `project_id`
  out, the provider now records the project the server was created in, which is always
  the API key's project.

**If a create already failed this way:** the server is marked tainted in your state, and
upgrading does not clear that. Run `terraform untaint teraswitch_metal.<name>` before the
next apply, or it will destroy the server and order another.

## [0.0.11] - 2026-12-14

### Fixed

- **`desired_power_state`** on `teraswitch_metal` and `teraswitch_cloud_compute`: changing it
  failed with `415 Unsupported Media Type`. The provider sent the power command as a query
  parameter; the API reads it from a JSON body. The command is now sent in the body.

## [0.0.10] - 2026-07-23

### Deprecated

- **`teraswitch_cloud_compute`**: cloud instances are no longer orderable. Creating a
  new instance now fails fast with a clear error (the API returns HTTP 410 Gone). The
  resource is marked deprecated. Existing instances remain fully manageable — read,
  power, and destroy are unchanged.

## [0.0.9] - 2025-03-05

### Added

- **NEW**: `teraswitch_ssh_key` resource for managing SSH keys
  - Create and delete SSH keys in your project
  - Full lifecycle management with proper state handling
- **NEW**: `teraswitch_ssh_keys` data source for querying all SSH keys in a project
- **NEW**: `teraswitch_metal_tiers` data source for querying available metal tiers with pricing
- **NEW**: `teraswitch_regions` data source for querying available regions
  - Supports filtering by service type (Metal, Instance, ObjectStorage, BlockStorage)
- **NEW**: `teraswitch_tags` data source for querying all tags in use across the project

### Enhanced

- Updated API client with new endpoints
- Added comprehensive documentation and examples for all new resources and data sources

### Fixed

- Fixed metal resource Delete function to use configured project ID and API URL instead of hardcoded values
- Fixed metal and cloud_compute resources saving state even when power state update errors occurred (goto pattern bug)
- Added nil checks in metal and cloud_compute Create functions to prevent panics on empty API responses
- Added nil check for IP addresses to prevent panics when API returns null
- Added 30-minute timeout to metal `waitInstanceReady` to prevent indefinite hangs
- Added 15-minute timeout to cloud_compute `waitInstanceStatus` to prevent indefinite hangs
- Fixed incorrect error messages saying "Expected *client.Client" instead of "Expected *ProviderData" across all resources
- Fixed typo in volume resource error message ("Unable to create get v2 volume" → "Unable to delete v2 volume")
- Added nil check for error message in volume `findVolume` function
- Added overflow protection to `i64PtrToi32Ptr` helper function

## [0.0.8] - 2025-12-04

### Changed

- Bumped `github.com/hashicorp/terraform-plugin-framework` dependency

## [0.0.7] - 2025-01-30

### Added

- **NEW**: `teraswitch_metal` data source for querying existing metal servers
  - Supports all metal service attributes (IP addresses, pricing, status, configuration)
  - Comprehensive error handling and validation
  - Full schema documentation with examples
- **NEW**: Import functionality for `teraswitch_metal` resources
  - Import existing metal servers into Terraform state
  - Proper state initialization and refresh
  - Documentation with import examples

### Enhanced

- Improved metal resource documentation with import section
- Enhanced test coverage for data sources
- Better CI/CD reliability with proper test skipping
- Added comprehensive examples for data sources and imports

### Fixed

- Fixed metal resource schema description (was showing "network" instead of "metal service")
- Improved documentation generation workflow
- Enhanced test patterns to match existing provider conventions

## [0.0.6] - 2025-01-15

### Changed

- **BREAKING**: Updated minimum Go version requirement from 1.21 to 1.24
- Updated Terraform Plugin Framework from v1.12.0 to v1.16.0
- Updated Terraform Plugin Framework Validators from v0.14.0 to v0.18.0
- Updated Terraform Plugin Go from v0.24.0 to v0.29.0
- Updated Terraform Plugin Testing from v1.10.0 to v1.13.3
- Updated Terraform Plugin Docs from v0.19.4 to v0.23.0
- Updated oapi-codegen from v2.4.1 to v2.5.0

### Fixed

- Fixed code generation workflow by ensuring Terraform CLI is available
- Updated GoReleaser configuration to v2 format for compatibility with latest GoReleaser
- Improved error handling in HTTP response body cleanup due to package changes
- Fixed unused variable assignment in volume resource due to package changes

## [0.0.3] - 2024-07-28

### Added

- Enhanced documentation for all resources (cloud_compute, metal, network, volume)
- Added comprehensive examples for all resource types
- Added example configurations in `examples/resources/` directory

### Changed

- Updated provider documentation with better usage examples
- Improved resource documentation with detailed attribute descriptions
- Updated network resource configuration

### Fixed

- Improved resource examples and documentation clarity

## [0.0.2] - 2024-07-28

### Fixed

- Fixed GitHub Actions release workflow configuration
- Corrected release action permissions and settings

## [0.0.1] - 2024-07-28

### Added

- Initial release of Terraform Provider for Teraswitch
- Support for managing Teraswitch cloud resources
- **Resources:**
  - `teraswitch_cloud_compute` - Manage cloud compute instances
  - `teraswitch_metal` - Manage bare metal servers with power state control
  - `teraswitch_network` - Manage network resources
  - `teraswitch_volume` - Manage storage volumes
- **Provider Configuration:**
  - API key authentication
  - Project ID specification
- **Features:**
  - Complete CRUD operations for all resources
  - Import functionality for existing resources
  - Comprehensive validation and error handling
  - Generated client code using oapi-codegen
- **Development Tools:**
  - Automated testing with GitHub Actions
  - Dependabot for dependency updates
  - golangci-lint for code quality
  - Terraform Plugin Framework for modern provider development

### Requirements

- Terraform >= 1.0
- Go >= 1.21 (initial release)
