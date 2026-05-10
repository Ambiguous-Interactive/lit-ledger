# =============================================================================
# Lit Ledger — Dev Container Dockerfile
# =============================================================================
# WHY THIS FILE EXISTS (do not remove without understanding the issue):
#
# The base image mcr.microsoft.com/devcontainers/go:2-1.26-bookworm ships with
# the Oryx SDK manager, which registers a Yarn apt repository at:
#   /etc/apt/sources.list.d/yarn.list
#
# The Yarn repository's GPG signing key (fingerprint 62D54FD4003F6525) is no
# longer trusted by apt in Debian Bookworm.  When devcontainer features
# (specifically ghcr.io/devcontainers/features/python:1) run `apt-get update`
# during installation they hit:
#
#   GPG error: https://dl.yarnpkg.com/debian stable InRelease:
#   The following signatures couldn't be verified because the public key is
#   not available: NO_PUBKEY 62D54FD4003F6525
#   E: The repository 'https://dl.yarnpkg.com/debian stable InRelease' is not
#      signed.
#
# apt-get exits with code 100, aborting the entire container build.
#
# FIX: Remove the Yarn apt source list before the features layer runs, then
# clean the apt lists cache so every subsequent `apt-get update` starts from
# a known-good state.
#
# Node.js (which includes Yarn/npm) is installed by the devcontainer Node feature
# declared in devcontainer.json, so removing the Yarn apt source
# has no functional impact.
# =============================================================================

# Keep the Go version segment in major.minor form (for example 1.26):
# mcr devcontainer Go tags like 2-1.26-bookworm exist, while patch variants
# like 2-1.26.2-bookworm may not.
FROM mcr.microsoft.com/devcontainers/go:2-1.26-bookworm

# Remove the broken Yarn apt repository that ships inside the base image via
# the Oryx SDK manager.  The missing GPG key causes every downstream
# `apt-get update` to fail with exit code 100.
# Also clear the stale apt cache so subsequent `apt-get update` calls fetch
# fresh, clean indices without any residual Yarn repository state.
RUN rm -f /etc/apt/sources.list.d/yarn.list \
    && rm -rf /var/lib/apt/lists/*
