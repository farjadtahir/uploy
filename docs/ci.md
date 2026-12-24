# Deploy from GitHub Actions or GitLab

```sh
uploy ci github staging
uploy ci gitlab staging
```

This writes a pipeline for one target and lists what to store in your CI settings. It never replaces an existing file. Use `--dry-run` to read it first.

The pipeline starts only when you start it. It downloads a fixed UpLoy version, checks it against `SHA256SUMS`, and keeps SSH host checking on.

## What to store

| Name | What it holds |
|---|---|
| `SSH_PRIVATE_KEY` | A key made only for deploys, without a passphrase. |
| `SSH_KNOWN_HOSTS` | The output of `ssh-keyscan your.server` (add `-p` for another port). Compare the key with what your host gives you before trusting it. |
| FTP password or cPanel token | For FTP, FTPS and cPanel, under the name in `password_env`. |

On GitHub, store keys, passwords and webhook addresses as secrets, and other `${NAMES}` from `uploy.yaml` as variables. On GitLab, store them all as CI variables and mask or protect them.

A protected target is confirmed by the pipeline itself. To have a person approve each run, add required reviewers to the environment in GitHub, or protect the environment in GitLab, where your plan allows it.
