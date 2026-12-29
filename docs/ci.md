# Deploy from GitHub Actions or GitLab

## The UpLoy action

With `uploy.yaml` in your repository, these lines deploy it (from UpLoy 0.11.0):

```yaml
on:
  push:
    branches: [main]
concurrency: deploy-staging
jobs:
  deploy:
    runs-on: ubuntu-latest
    steps:
      - uses: actions/checkout@v5
      - uses: farjadtahir/uploy@v0.12.0
        with:
          target: staging
          ssh-private-key: ${{ secrets.SSH_PRIVATE_KEY }}
          ssh-known-hosts: ${{ secrets.SSH_KNOWN_HOSTS }}
```

| Input | Use |
|---|---|
| `target` | Required. The target in `uploy.yaml`. |
| `ssh-private-key`, `ssh-known-hosts` | For SSH and SFTP. See the table below. |
| `confirm` | The target's name again, needed for a protected target. |
| `rollback-on-failure` | `true` unless you set `false`. |
| `working-directory` | The folder that holds `uploy.yaml`. |
| `version` | The UpLoy release to run. |

For an FTP password, a cPanel token or `${NAMES}` from `uploy.yaml`, add them under `env:` on the same step. For a PHP site over FTP or cPanel, run `composer install --no-dev` in a step before it. The action needs a Linux runner.

## A full workflow file

```sh
uploy ci github staging
uploy ci gitlab staging
```

This writes a pipeline for one target and lists what to store in your CI settings. It never replaces an existing file. Use `--dry-run` to read it first.

The pipeline starts only when you start it, unless you ask for `uploy ci github staging --on-push main`. That is refused for protected targets. It downloads a fixed UpLoy version, checks it against `SHA256SUMS`, and keeps SSH host checking on.

## What to store

| Name | What it holds |
|---|---|
| `SSH_PRIVATE_KEY` | A key made only for deploys, without a passphrase. |
| `SSH_KNOWN_HOSTS` | The output of `ssh-keyscan your.server` (add `-p` for another port). Compare the key with what your host gives you before trusting it. |
| FTP password or cPanel token | For FTP, FTPS and cPanel, under the name in `password_env`. |

On GitHub, store keys, passwords and webhook addresses as secrets, and other `${NAMES}` from `uploy.yaml` as variables. On GitLab, store them all as CI variables and mask or protect them.

A protected target is confirmed by the pipeline itself. To have a person approve each run, add required reviewers to the environment in GitHub, or protect the environment in GitLab, where your plan allows it.
