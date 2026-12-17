# Repository Settings

Settings the maintainer applies by hand in the GitHub UI. Nothing in this file is
applied automatically; it is a checklist.

## Branch protection

Settings > Branches, rule for `main`.

- [ ] Require a pull request before merging
- [ ] Require status checks to pass: `test (ubuntu-latest)`, `lint`, `docs`,
      `changelog`, each with GitHub Actions as the source. `test (macos-latest)`
      still runs but is not required: hosted macOS runners can queue until the
      job is cancelled, which would block every merge
- [ ] Require branches to be up to date before merging
- [ ] Do not allow bypassing the above settings, so the maintainer's changes go
      through pull requests too
- [ ] Block force pushes and deletions

Branch protection does not apply to release tags (`v*`); pushing a tag still
runs the release workflow.

## Pull requests

Settings > General > Pull Requests.

- [ ] Allow squash merging only, with the pull request title as the commit title
- [ ] Automatically delete head branches

## Pages

Settings > Environments > `github-pages` > Deployment branches and tags.

- [ ] Allow tags matching `v*`, since the docs site publishes on release tags

## Security

Settings > Code security.

- [ ] Enable private vulnerability reporting, which [SECURITY.md](../SECURITY.md)
      depends on
- [ ] Enable Dependabot alerts
- [ ] Enable Dependabot security updates

## Actions

Settings > Actions > General.

- [ ] Workflow permissions: keep the default `GITHUB_TOKEN` permission read-only
- [ ] Fork pull request workflows: require approval for first-time contributors

Together these keep code from a fork pull request away from the release secrets
(`AUR_SSH_KEY`, `HOMEBREW_TAP_TOKEN`).
