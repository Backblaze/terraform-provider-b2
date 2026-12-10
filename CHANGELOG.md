# Changelog
All notable changes to this project will be documented in this file.

The format is based on [Keep a Changelog](https://keepachangelog.com/en/1.0.0/),
and this project adheres to [Semantic Versioning](https://semver.org/spec/v2.0.0.html).

## [Unreleased]

### Fixed
* `b2_bucket` refresh and the read after update now load the bucket from the service when the application key is restricted to that bucket. File lock, default encryption, lifecycle rules and revision are no longer replaced by cache defaults, so a plan does not destroy and recreate a locked bucket.

## [0.15.0] - 2026-11-30

### Changed
* SSE-C key changes are detected using a computed SHA-256 `key_fingerprint`; raw `secret_b64` is cleared from resource state. Once a fingerprint exists, changing the key or key ID replaces the file version. Refresh derives a fingerprint from any legacy `secret_b64` still in state, so a changed key or key ID can replace the file version on the next plan; only state with neither a fingerprint nor a stored secret (for example an imported file version) cannot detect rotations until a deliberate replacement establishes a baseline. On upgrade, review `terraform plan`; confirm the local source is available before using `terraform apply -replace=<resource address>` to opt in. Consider `create_before_destroy` to upload the replacement before deleting the old version. Treat existing state backups and saved plans as sensitive.
* **Breaking change:** Mark `b2_bucket_file_signed_url.signed_url` as sensitive. Terraform outputs that expose this attribute must declare `sensitive = true`. Terraform state still stores the value in plaintext.
* **Breaking change:** The `id` of `b2_bucket_file_signed_url` no longer holds the signed URL; read `signed_url` instead. Its non-credential ID is `<bucket_id>/<file_name>/<duration>`.
* **Breaking change:** `b2_bucket_files` now bounds listings with `max_results` (default 10000, maximum 100000), and a read that matches more entries fails instead of returning a listing. Earlier versions had no limit, so a configuration that reads a larger folder (for example 15000 file versions) now fails every `terraform plan` and `refresh` after upgrade. Set `max_results` high enough to cover the folder (up to 100000) or narrow `folder_name`.
* **Breaking change:** `b2_bucket_file_version` now compares the local `source` content with the stored B2 checksum during planning and replaces the file version (delete and re-upload) when they differ, for example when a generated file is rewritten at the same path. Earlier versions showed an empty plan for such changes. Expect new replacement plans on upgrade; comparison is skipped when no usable checksum or readable regular source file is available. Consider `create_before_destroy` to upload the replacement before deleting the old version.
* A failed call to the Python bindings now returns the operation and the reported error (for example `unauthorized`) instead of the helper's full Python traceback.

### Fixed
* Preserve application-key replacement plans when bucket restrictions change, including narrowing access; suppress only equivalent bucket-alias migration values.
* Derive `b2_bucket_file` and `b2_bucket_files` data-source IDs from bucket and path instead of provider credentials. IDs change on the next refresh.
* Advertise the provider registry address in debug reattach configuration.
* Restrict extracted bindings executables to owner-only permissions.
* Preserve the exact embedded bindings bytes when extracting the executable.
* Synchronize all access to the cached bindings executable path.
* Explain bindings execution failures caused by permissions, noexec temporary directories, or an incompatible executable format.
* Decode binding input and encode output as UTF-8 regardless of the system locale.
* Remove extracted bindings after provider tests and when extraction fails.
* Report the bucket name and original error when a failed bucket update cannot be rolled back.
* Treat deletion of an already-deleted bucket as a successful no-op.
* Stop the bindings process and its workers when an operation is canceled, and preserve cancellation and deadline errors.
* Remove externally deleted `b2_bucket_file_version` versions from state during refresh while preserving other API errors.
* Return folder prefixes instead of nested files in non-recursive `b2_bucket_files` listings.
* Allow `default_retention` mode `none` to clear bucket default retention without a perpetual Terraform diff; reject a retention period with mode `none`
* Populate the deprecated `allowed.bucket_id` and `allowed.bucket_name` fields of `b2_account_info` from the first allowed bucket.
* Default omitted `duration` in `b2_bucket_file_signed_url` to 86400 seconds (one day) instead of sending zero seconds
* Length-validation errors now report the field's length instead of its value.

### Security
* Redact sensitive values from debug logs and returned Python bindings errors, and redact signed URLs and webhook custom header values from debug logs. Debug logs retain the full redacted bindings stderr; only the returned Terraform error is reduced.
* Upgrade golang.org/x/net to v0.62.0 (GO-2026-6860, GO-2026-6866)
* Upgrade the Go toolchain and CI/release builds to Go 1.26.11 to fix a reachable net/http vulnerability (GO-2026-6859)

### Infrastructure
* Run acceptance tests against the pinned B2 Simulator in pull-request and release CI, and run real-B2 acceptance tests weekly or on manual dispatch; the live run fails when its credentials are missing, and a failed scheduled run opens or updates an issue.
* Require a successful real-B2 acceptance run on the tagged commit before publishing a release.
* Run acceptance tests per platform, fail CI when any acceptance job is skipped, and move the macOS jobs from the retired macOS 14 runners to `macos-15` and `macos-15-intel`.
* Make the examples self-contained and add an offline validation target.
* Verify the Simulator checkout in the `test` job against `SIMULATOR_REVISION` and fail early when the Simulator deploy key is missing, restoring the CI policy tests.
* Run the Python bindings tests and the default-retention round-trip acceptance test against a local b2-simulator (backblaze-labs/b2-simulator, `B2_SIMULATOR_DIR`) instead of b2sdk's in-process `RawSimulator`; the retention test's cleanup advances the simulator's virtual clock instead of editing stored retention.
* Strengthen data-source acceptance test assertions to compare collection counts and concrete values (bucket IDs, capabilities, options, file-version collections) instead of absent root keys.
* Allow offline CI runs without a packaged bindings fixture while requiring it in the provider CI.
* Pin Python build dependencies, run Python bindings tests in CI, and validate SDK harness rows without relying on their order or count.
* Gate tagged releases on CI, restrict workflow token permissions, and pin actions to commits.
* Add regression tests for known defects. Tests for defects that are still present are excluded from `make test` and run with `make test-known-defects` (Go, build tag `knowndefect`) or `python -m pytest python-bindings/tests -m known_defect --runxfail` (Python)
* Add `Security` (govulncheck via `make vulncheck`) and `CodeQL` (Go) GitHub Actions workflows for static security analysis
* The repository-owned `upload.stall` resilience check now stalls the upload for 130 s instead of 60 s, just above the 128 s upload timeout of the pinned b2sdk, so the client abandons the stalled request, gets a new upload URL and retries
* Remove the `auth.clock_expiry` resilience check from the repository-owned `.sdkharness` registry: no provider operation outlives its own authorization, because every operation runs as a fresh process with in-memory account info

## [0.14.1] - 2026-10-23

### Fixed
* Upgrade b2sdk to v2.13.2
* `Retry-After` on 5xx responses and retry 408 upload responses are now honored

### Infrastructure
* Upgrade golang.org/x/net to v0.61.0, x/crypto to v0.58.0, x/mod to v0.42.0, x/text to v0.43.0, and the documentation tool's goldmark to v1.8.6, including required transitive updates
* Upgrade the Go toolchain and CI/release builds to Go 1.26.10 to reject compromised eMudhra intermediate certificates (CVE-2026-111943)
* Require certifi 2026.10.23 or newer, including removal of emSign Root CA - C1 and emSign ECC Root CA - C3, and bootstrap pip 26.2.2 from a hash-verified wheel before installing Python dependencies to address the eMudhra CA compromise
* Harden the repository-owned `.sdkharness` checks: conformance failures against the simulator (auth, unreachable, provider crash) are reported as failures rather than could-not-run, the health check proves the object is deleted directly against the simulator, and resilience checks refuse cleanly when run directly
* Retry Intel-Mac acceptance tests after transient DNS-resolution failures, while still failing persistent DNS errors
* Force LF line endings for the `.sdkharness` harness files so the repository-owned contract test passes under git autocrlf on Windows
* Make the SDK harness contract test portable to Windows by skipping its POSIX executable-bit assertion while retaining the script existence check
* Make the `.sdkharness` conformance checks report the real exception (for example `KeyError: 'capabilities'`) instead of the Terraform resource address

## [0.14.0] - 2026-09-16

### Changed
* `default_server_side_encryption` on `b2_bucket`: no longer accepts `none`. B2 applies SSE-B2 (AES256) as the default server-side encryption to every bucket, existing ones included; a configuration that still declares `none` must drop the block or set `SSE-B2` before upgrading. When omitted, the server default applies
* `default_server_side_encryption` on `b2_bucket`: when omitted, the provider no longer sends a value from stored state; previously it silently re-sent the last value read from B2 on every update, with no visible diff in the plan
* `server_side_encryption` on `b2_bucket_file_version`: no longer accepts `none` (it was never valid); when omitted, the file gets the bucket default

### Fixed
* Ignore `bucket_info` key case differences in `b2_bucket` resource, which caused a permanent diff
* Ignore `file_info` key case differences in `b2_bucket_file_version` resource, which caused the file to be re-uploaded on every apply
* Stop re-uploading `b2_bucket_file_version` files whose `file_info` gained a key from B2, such as `sse_c_key_id` or `large_file_sha1`
* Warn when `file_info` in `b2_bucket_file_version` resource sets a key that B2 sets itself, such as `sse_c_key_id` or `large_file_sha1`
* Stop `b2_bucket` `lifecycle_rules` order diffs caused by B2 not guaranteeing the rule order (a permanent plan and needless `revision` bumps on every apply)
* `server_side_encryption` on `b2_bucket_file_version`: when omitted, fixed a perpetual plan diff that forced the file to be re-created (re-uploaded) on every apply once the bucket default is SSE-B2

### Infrastructure
* Add `make test` target running unit tests and run them in CI
* Upgrade `google.golang.org/grpc` to v1.83.2
* Build Linux Python bindings on Debian bookworm, as Debian bullseye security packages are no longer available

## [0.13.2] - 2026-07-27

### Infrastructure
* Upgrade `google.golang.org/grpc` to v1.82.1 to address GHSA-hrxh-6v49-42gf

## [0.13.1] - 2026-07-17

### Infrastructure
* Upgrade `golang.org/x/crypto` to v0.52.0 to address CVE-2026-39829

## [0.13.0] - 2026-06-29

### Added
* Add `expiration_timestamp` to `b2_application_key` resource and data source
* Add `valid_duration_in_seconds` to `b2_application_key` resource

### Fixed
* Update `revision` in state after updating a `b2_bucket` resource

### Infrastructure
* Upgrade Terraform versions in CI to 1.14 and 1.13
* Use ruff as a python-bindings formatter/linter
* Add `govulncheck` to developer tools
* Upgrade Go to 1.25
* Upgrade Go toolchain to 1.25.11 to address GO-2026-5039 and GO-2026-5037
* Upgrade `golang.org/x/net` to v0.55.0 to address GO-2026-5026

## [0.12.1] - 2026-02-21

### Fixed
* Use B2 Native API v3 when using deprecated `bucket_id`

## [0.12.0] - 2025-12-04

### Added
* Add `buckets` list to `b2_account_info` data source to support multi-bucket application keys
* Add `bucket_ids` list to `b2_application_key` resource and data source to support multi-bucket application keys
* Add `recommended_part_size` and `absolute_minimum_part_size` to `b2_account_info` data source

### Changed
* Migrate to B2 native api v4
* Upgraded b2sdk from v2.8.0 to v2.10.1

### Deprecated
* Deprecate `bucket_name` and `bucket_id` in `b2_account_info` data source in favor of `buckets` list
* Deprecate `bucket_id` in `b2_application_key` resource and data source in favor of `bucket_ids` list

### Fixed
* Remove setting fields as optional in various data sources

### Infrastructure
* Upgrade pyinstaller to 6.17.0

## [0.11.0] - 2025-10-27

### Added
* Add `days_from_starting_to_canceling_unfinished_large_files` to the bucket lifecycle rules

### Changed
* Upgraded b2sdk from v2.4.1 to v2.8.0
* Use `b2sdk.v2` in python bindings

### Infrastructure
* Upgrade pyinstaller to 6.11.1
* Use `go vet` for linting
* Use Go 1.24.1
* Use `golangci-lint` for linting and formatting
* Deprecate macOS 13
* Deprecate Windows 2019
* Upgrade supported Terraform versions to 1.13 and 1.12

### Fixed
* Fix an issue with missing `content_md5` in case the file has been uploaded as a large file

## [0.10.0] - 2025-01-10

### Added
* Added support for Event Notifications via `b2_bucket_notification_rules` resource and data source

### Infrastructure
* Replace deprecated macos-12 with macos-13
* Use crazy-max/ghaction-import-gpg action as a replacement of deprecated paultyng/ghaction-import-gpg
* Use Python 3.13 for embedded pybindings

## [0.9.0] - 2024-10-20

### Infrastructure
* Replace removed macOS 11 Big Sur in favour of macOS 12 Monterey in CI/CD
* Add support for Windows
* Use Python 3.12 for embedded pybindings
* Use Go 1.22

### Fixed
* Fixed `allowed_operations` stability issue
* Use macos-14 for ARM as macos-13-large is Intel
* Clarified the purpose of the `endpoint`/`B2_ENDPOINT` configuration value

## [0.8.12] - 2024-06-20

### Infrastructure
* Fixed goreleaser v2 configuration

## [0.8.11] - 2024-06-20

### Infrastructure
* Fixed continuous delivery issue caused by goreleaser update

## [0.8.10] - 2024-06-20

### Changed
* Upgraded b2sdk from v1.18.0 to v2.4.1
* Upgraded pyinstaller from v6.3.0 to v6.8.0

## [0.8.9] - 2024-01-05

### Changed
* Upgraded github.com/cloudflare/circl from v1.3.3 to v1.3.7

### Fixed
* Fixed bucket update when is_file_lock_enabled is not set

## [0.8.8] - 2023-12-28

### Changed
* Upgraded pyinstaller to v6.3.0

## [0.8.7] - 2023-12-27

### Changed
* Upgraded github.com/hashicorp/terraform-plugin-sdk to v2.31.0

## [0.8.6] - 2023-12-22

### Fixed
* Fix arm64 builds

## [0.8.5] - 2023-11-24

### Changed
* Upgraded go to 1.20 and github.com/hashicorp/terraform-plugin-sdk to v2.30.0

### Infrastructure
* Disable changelog verification for dependabot PRs
* Upgrade macOS version in CI/CD
* Upgrade Terraform version for ACC tests
* Run ACC tests for all supported Terraform versions
* Do not use deprecated `::set-output` GitHub Actions command in favor of `GITHUB_OUTPUT` env

### Fixed
* Reconcile missing Application Key caused by the resource drift
* Fix reconciliation of missing Bucket caused by the resource drift
* Fix bucket cleanup after failed creation

## [0.8.4] - 2023-03-13

### Infrastructure
* Upgraded terraform-plugin-docs 0.5.1 -> 0.13.0
* Upgraded golang.org/x/net v0.0.0-20220127200216-cd36cc0744dd -> 0.7.0

## [0.8.3] - 2023-02-20

### Infrastructure
* Upgraded golang.org/x/net 0.5.0 -> 0.7.0

## [0.8.2] - 2023-02-17

### Infrastructure
* Upgraded goutils 1.1.0 -> 1.1.1 and aws to 1.33.0
* Ensured that changelog validation only happens on pull requests

## [0.8.1] - 2022-06-24

### Changed
* Upgraded github.com/hashicorp/terraform-plugin-sdk/ to v2.17.0 and github.com/hashicorp/go-getter to v1.6.2

### Fixed
* Fixed golangcli-lint breaking on Github

## [0.8.0] - 2022-03-27

### Added
* Added importer for b2_bucket and b2_application_key resources
* Added signed URL as data source to allow downloading files from private bucket during provisioning without storing an API key

### Changed
* Upgraded go to 1.18 and github.com/hashicorp/terraform-plugin-sdk/ to v2.12.0
* Upgraded b2sdk to 1.14.1, which allowed using improved API calls for listing files and making Python parts simpler
* Upgraded PyInstaller to 4.10, which should help resolve some issues with running on Apple M1 silicon

## [0.7.1] - 2021-10-14

### Changed
* When a bucket that is in state no longer exists, warning is logged and the bucket is removed from state

## [0.7.0] - 2021-09-24

### Fixed
* Fix for static linking of Python bindings for Linux (CD uses python container)

## [0.6.1] - 2021-09-01

### Changed
* When deleting bucket that bucket no longer exists, error is silently ignored
* Terraform 1.0.0 or later required

## [0.6.0] - 2021-07-06

### Added
* Support SSE-C encryption mode for files
* Initial (experimental) support for Alpine Linux
* Support for Apple M1 (arm64) architecture on Mac OS (for main plugin binary, Python bindings will still use Rosetta)

## [0.5.0] - 2021-05-31

### Added
* Support isFileLockEnabled for buckets
* Support defaultRetention for buckets

### Fixed
* Fix acceptance tests breaking when new response fields are added to the API

### Changed
* Upgraded b2sdk version to 1.8.0

## [0.4.0] - 2021-04-08

### Added
* Show S3-compatible API URL in `b2_account_info` data source

### Fixed
* Upgrade b2sdk version - fix for server response change regarding SSE

## [0.3.0] - 2021-03-27

### Added
* Added `b2_account_info` data source
* Add support for SSE-B2 server-side encryption mode

### Changed
* Better handling sensitive data in Terraform logs
* Upgrade b2sdk version `>=1.4.0,<2.0.0`

## [0.2.1] - 2021-02-11

### Changed
* Upgrade b2sdk version

### Fixed
* Append Terraform versions to the User-Agent
* Fix the defaults for lifecycle rules #4

## [0.2.0] - 2021-01-22

### Added
* Added `b2_bucket` data source
* Added `b2_bucket_file` data source
* Added `b2_bucket_files` data source
* Added `b2_application_key` resource
* Added `b2_bucket` resource
* Added `b2_bucket_file_version` resource

### Changed
* Extended `b2` provider
* Extended `b2_application_key` data source
* Improved python bindings

## [0.1.0] - 2020-11-30

### Added
* Implementation of PoC (simple `b2_application_key` data source)

[Unreleased]: https://github.com/Backblaze/terraform-provider-b2/compare/v0.15.0...HEAD
[0.15.0]: https://github.com/Backblaze/terraform-provider-b2/compare/v0.14.1...v0.15.0
[0.14.1]: https://github.com/Backblaze/terraform-provider-b2/compare/v0.14.0...v0.14.1
[0.14.0]: https://github.com/Backblaze/terraform-provider-b2/compare/v0.13.2...v0.14.0
[0.13.2]: https://github.com/Backblaze/terraform-provider-b2/compare/v0.13.1...v0.13.2
[0.13.1]: https://github.com/Backblaze/terraform-provider-b2/compare/v0.13.0...v0.13.1
[0.13.0]: https://github.com/Backblaze/terraform-provider-b2/compare/v0.12.1...v0.13.0
[0.12.1]: https://github.com/Backblaze/terraform-provider-b2/compare/v0.12.0...v0.12.1
[0.12.0]: https://github.com/Backblaze/terraform-provider-b2/compare/v0.11.0...v0.12.0
[0.11.0]: https://github.com/Backblaze/terraform-provider-b2/compare/v0.10.0...v0.11.0
[0.10.0]: https://github.com/Backblaze/terraform-provider-b2/compare/v0.9.0...v0.10.0
[0.9.0]: https://github.com/Backblaze/terraform-provider-b2/compare/v0.8.12...v0.9.0
[0.8.12]: https://github.com/Backblaze/terraform-provider-b2/compare/v0.8.11...v0.8.12
[0.8.11]: https://github.com/Backblaze/terraform-provider-b2/compare/v0.8.10...v0.8.11
[0.8.10]: https://github.com/Backblaze/terraform-provider-b2/compare/v0.8.9...v0.8.10
[0.8.9]: https://github.com/Backblaze/terraform-provider-b2/compare/v0.8.8...v0.8.9
[0.8.8]: https://github.com/Backblaze/terraform-provider-b2/compare/v0.8.7...v0.8.8
[0.8.7]: https://github.com/Backblaze/terraform-provider-b2/compare/v0.8.6...v0.8.7
[0.8.6]: https://github.com/Backblaze/terraform-provider-b2/compare/v0.8.5...v0.8.6
[0.8.5]: https://github.com/Backblaze/terraform-provider-b2/compare/v0.8.4...v0.8.5
[0.8.4]: https://github.com/Backblaze/terraform-provider-b2/compare/v0.8.3...v0.8.4
[0.8.3]: https://github.com/Backblaze/terraform-provider-b2/compare/v0.8.2...v0.8.3
[0.8.2]: https://github.com/Backblaze/terraform-provider-b2/compare/v0.8.1...v0.8.2
[0.8.1]: https://github.com/Backblaze/terraform-provider-b2/compare/v0.8.0...v0.8.1
[0.8.0]: https://github.com/Backblaze/terraform-provider-b2/compare/v0.7.1...v0.8.0
[0.7.1]: https://github.com/Backblaze/terraform-provider-b2/compare/v0.7.0...v0.7.1
[0.7.0]: https://github.com/Backblaze/terraform-provider-b2/compare/v0.6.1...v0.7.0
[0.6.1]: https://github.com/Backblaze/terraform-provider-b2/compare/v0.6.0...v0.6.1
[0.6.0]: https://github.com/Backblaze/terraform-provider-b2/compare/v0.5.0...v0.6.0
[0.5.0]: https://github.com/Backblaze/terraform-provider-b2/compare/v0.4.0...v0.5.0
[0.4.0]: https://github.com/Backblaze/terraform-provider-b2/compare/v0.3.0...v0.4.0
[0.3.0]: https://github.com/Backblaze/terraform-provider-b2/compare/v0.2.1...v0.3.0
[0.2.1]: https://github.com/Backblaze/terraform-provider-b2/compare/v0.2.0...v0.2.1
[0.2.0]: https://github.com/Backblaze/terraform-provider-b2/compare/v0.1.0...v0.2.0
[0.1.0]: https://github.com/Backblaze/terraform-provider-b2/compare/240851d...v0.1.0
