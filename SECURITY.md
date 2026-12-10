# Security Policy

Per the release process, a security fix ships as its own release and is never combined with a breaking change — see [README.release.md](README.release.md).

## Supported versions

Please check the latest released version when reporting a security issue. Maintainers will assess reports affecting older versions case by case.

## Advisory coverage

GitHub's advisory database does not list Terraform as a supported ecosystem. An advisory for this provider cannot generate Dependabot alerts for Terraform Registry users through a Terraform dependency. Go is a supported ecosystem, so an advisory mapped to the provider's Go module may alert repositories that depend on that module; this does not establish coverage for Terraform configurations. The repository's Dependabot configuration checks its Go dependencies for version updates, not the provider versions used by Terraform users.

## Reporting a vulnerability

Bugcrowd remains the primary intake for suspected vulnerabilities. Please report them privately through [Backblaze's Bugcrowd program](https://bugcrowd.com/engagements/backblaze), as directed by the [Backblaze Trust Center](https://www.backblaze.com/company/trust-center). Do not open a public GitHub issue for a security report.

Include the affected version, a description of the issue, steps to reproduce it, and any relevant impact. Do not include credentials or other sensitive customer data.

Please allow time for the maintainers to investigate and coordinate a fix before disclosing the issue publicly. The security team can coordinate follow-up and disclosure through the reporting channel.
