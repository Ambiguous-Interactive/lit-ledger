# Changelog

<!-- markdownlint-disable MD024 -->

All notable changes to this project are documented in this file.

The format is based on Keep a Changelog and this project adheres to Semantic Versioning.

## [Unreleased]

### Changed

- Upgraded release automation to generate multi-platform binaries and multi-arch Docker images.

### Fixed

- Corrected SQLite constraint error classification when errors are wrapped with errors.Join so API responses map to the right conflict/bad-request codes.
- Standardized runtime SQLite DSNs on modernc pragma parameters for Calibre reads, backup integrity checks, and VACUUM INTO busy-timeout handling.

## [v0.1.0] - 2026-04-10

### Added

- Initial public release.

<!-- markdownlint-enable MD024 -->
