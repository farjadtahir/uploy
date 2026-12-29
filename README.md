<p align="center">
  <img src="docs/banner.svg" alt="UpLoy: plan, approve and deploy Laravel, Symfony, CodeIgniter, WordPress, PHP and static sites" width="100%">
</p>

<p align="center">
  <a href="https://github.com/farjadtahir/uploy/releases"><img src="https://img.shields.io/github/v/release/farjadtahir/uploy?include_prereleases&label=release" alt="Latest release"></a>
  <a href="https://github.com/farjadtahir/uploy/actions/workflows/ci.yml"><img src="https://github.com/farjadtahir/uploy/actions/workflows/ci.yml/badge.svg" alt="Checks"></a>
  <a href="LICENSE"><img src="https://img.shields.io/github/license/farjadtahir/uploy" alt="Apache 2.0 license"></a>
</p>

<p align="center">
  <a href="#install">Install</a> ·
  <a href="#quick-start">Quick start</a> ·
  <a href="#supported-projects">Projects</a> ·
  <a href="#connection-methods">Connections</a> ·
  <a href="#commands">Commands</a> ·
  <a href="#deploy-with-github-actions">GitHub Actions</a> ·
  <a href="#configuration">Configuration</a> ·
  <a href="#ai-assistants">AI assistants</a>
</p>

UpLoy is an open source deployment tool for web projects. It shows you exactly what will change, waits for your approval, then deploys. It ships as a single program with nothing extra to install on the server.

> **Early release.** Try it on a staging server first.

## Highlights

| | |
|---|---|
| **Plan before apply** | See every added, changed and removed file, and every server command. |
| **Safe releases** | Over SSH the live site switches in one step. |
| **Rollback** | Return to an earlier release with one command. |
| **Several servers** | Deploy to all of them and switch them together. |
| **Notifications** | Tell Slack or your own webhook what happened. |
| **Secrets stay home** | `.env` files, keys and certificates are never uploaded. |
| **Protected targets** | Require a typed confirmation for production. |
| **AI ready** | Assistants can plan and request a deploy. You approve it. |
| **GitHub Actions and GitLab** | One command writes the pipeline for a target. |

## See it in action

<p align="center">
  <img src="docs/terminal.svg" alt="UpLoy showing the changed files, then deploying to staging" width="90%">
</p>

<p align="center"><sub>Output from a small static site on a local test server.</sub></p>

## Install

Download the file for your computer from [Releases](https://github.com/farjadtahir/uploy/releases). The examples use version 0.11.0.

| Your computer | Status | File |
|---|---|---|
| macOS, Apple silicon | Supported | `uploy_0.11.0_darwin_arm64.tar.gz` |
| macOS, Intel | Supported | `uploy_0.11.0_darwin_amd64.tar.gz` |
| Linux, x86 64 bit | Supported | `uploy_0.11.0_linux_amd64.tar.gz` |
| Linux, ARM 64 bit | Supported | `uploy_0.11.0_linux_arm64.tar.gz` |
| Windows with WSL | Not yet tested | Use a Linux file |
| Windows, x86 64 bit | Experimental, not yet tested | `uploy_0.11.0_windows_amd64.tar.gz` |
| Windows, ARM 64 bit | Experimental, not yet tested | `uploy_0.11.0_windows_arm64.tar.gz` |

<details open>
<summary><b>macOS</b></summary>

```sh
tar -xzf uploy_0.11.0_darwin_arm64.tar.gz ./uploy
sudo mv uploy /usr/local/bin/
```

The program is not signed. If macOS blocks it, run `xattr -d com.apple.quarantine /usr/local/bin/uploy`.

</details>

<details>
<summary><b>Linux</b></summary>

```sh
tar -xzf uploy_0.11.0_linux_amd64.tar.gz ./uploy
sudo mv uploy /usr/local/bin/
```

</details>

<details>
<summary><b>Windows</b></summary>

**WSL (recommended).** Open your WSL terminal and follow the Linux steps. Keep your project and SSH key inside WSL.

**Native.** In PowerShell, from your downloads folder:

```powershell
tar -xzf uploy_0.11.0_windows_amd64.tar.gz ./uploy.exe
```

Move `uploy.exe` to a folder on your `PATH`. You also need the OpenSSH client for SSH and SFTP. The Windows program has been built but never run, so try it on a test server first. Keep shell scripts with Unix line endings.

</details>

To check a download, compare it with `SHA256SUMS` from the same release.

## Quick start

Run these inside your project folder:

```sh
uploy init              # detects the framework and asks a few questions
uploy check staging     # tests the connection and server, changes nothing
uploy plan staging      # shows what would change
uploy deploy staging    # asks first, then deploys
uploy rollback staging  # returns to the previous release
uploy releases staging  # shows who deployed what, and when
```

New here? Follow [Getting started](docs/getting-started.md).

## Supported projects

| Project | Recipe | What UpLoy does |
|---|---|---|
| **Laravel** | `laravel` | Keeps `storage`, `.env` and the SQLite database between releases. Over SSH also runs Composer, migrations and caching. |
| **Symfony** | `symfony` | Keeps `.env` and logs. Over SSH also runs Composer and Doctrine migrations. |
| **CodeIgniter 4** | `codeigniter` | Keeps `.env` and `writable`. Over SSH also runs Composer and migrations. |
| **WordPress** | `wordpress` | Protects `wp-config.php` and uploads. The WordPress database is not deployed. |
| **Drupal** | `drupal` | Keeps `settings.php` and uploaded files. Over SSH also runs Composer and Drush database updates. |
| **CakePHP** | `cakephp` | Keeps `app_local.php` and logs. Over SSH also runs Composer and migrations. |
| **Yii 2** | `yii2` | Keeps `runtime` and `web/assets`. Over SSH also runs Composer and migrations. |
| **Craft CMS** | `craftcms` | Keeps `.env` and `storage`. Over SSH also runs Composer and `craft up`. |
| **Node.js** | `node` | SSH only. Installs packages on the server, builds if there is a build script, then runs your restart command. |
| **Core PHP** | `php` | Deploys your files. Over SSH runs Composer if there is a `composer.json`. |
| **Static HTML** | `static` | Deploys your files as they are. |
| **Vue and React** | `static` | Builds on your computer and uploads only the built folder. |

**Other solutions** can use the `php` or `static` recipe with your own [hooks](#configuration). See [Configuration](docs/configuration.md) for framework setup.

## Connection methods

| | SSH | SFTP | FTPS | FTP | cPanel API |
|---|:---:|:---:|:---:|:---:|:---:|
| Plan, approve, deploy, rollback | ✓ | ✓ | ✓ | ✓ | ✓ |
| One step switch | ✓ | | | | |
| Server commands | ✓ | | | | |
| Encrypted | ✓ | ✓ | ✓ | | ✓ |

* **SSH** is best for your own server or VPS. The server must run Linux with `sh` and `tar`. Laravel also needs PHP and Composer.
* **SFTP and FTPS** suit shared hosting, including cPanel hosts.
* **cPanel API** (experimental) is for cPanel hosts that offer neither. It needs only an API token. It has not been run against a real cPanel server yet, so try it on a test site first. See [cPanel](docs/configuration.md#cpanel-api).
* **FTP** sends your password unprotected. Use it only if nothing else is available.
* **SSH and SFTP** use the `ssh` program and your existing key. SSH passwords are not supported.

For production, you can also set `branch`, `require_clean` and `database_backup`, and Laravel queue workers restart by themselves. See [protecting a target](docs/configuration.md#protecting-a-target).

Some frameworks need a setting or two on the server first. See [framework setup](docs/configuration.md).

For Laravel over SSH, create the settings file with `uploy env edit <target>` before the first deploy and point your web server at `<path>/current/public`. For WordPress, run `uploy env edit <target>` to create `wp-config.php`, and point the web server at `<path>/current`.

## Configuration

`uploy init` writes `uploy.yaml`. It is safe to commit because it holds no secrets.

```yaml
project: shop
recipe: laravel            # see Supported projects
exclude: [tests, "*.log"]  # never uploaded
keep_releases: 5
hooks:
  build: ["npm ci && npm run build"]   # on your computer
  before_activate: []                  # on the server, before the switch
  after_activate: []                   # on the server, after the switch
  # also before_deploy, deploy_failed, after_rollback and after_deploy_local
targets:
  staging:
    host: example.com      # or an alias from ~/.ssh/config
    user: deploy
    path: /var/www/shop
    health_check: https://staging.example.com
  production:
    host: ${PROD_HOST}
    user: deploy
    path: /var/www/shop
    approval: required     # you must type the target name
```

A target can have its own `hooks`. See [Hooks](docs/configuration.md#hooks).

Ready examples are in the [examples](examples) folder.

To check the whole file, including targets you are not using yet, run:

```sh
uploy validate
```

It reports unknown keys, wrong types and mistakes in any target, without connecting anywhere.

### Scripts and CI

```sh
uploy plan staging --json
uploy deploy staging --plan <id> --yes
uploy deploy production --confirm production --rollback-on-failure
```

## Deploy with GitHub Actions

Use the action (`uses: farjadtahir/uploy@v0.11.0`, see [the CI guide](docs/ci.md)), or let UpLoy write a full workflow.

UpLoy writes the workflow for you. Run this in your project:

```sh
uploy ci github staging             # creates .github/workflows/deploy-staging.yml
uploy ci github staging --dry-run   # shows it without creating the file
uploy ci github staging --on-push main   # also deploys on every push to main
```

1. Add what the command lists under **Settings > Secrets and variables > Actions** in your repository. For SSH that is:

   | Secret | What it holds |
   |---|---|
   | `SSH_PRIVATE_KEY` | A key made only for deploys, without a passphrase |
   | `SSH_KNOWN_HOSTS` | The output of `ssh-keyscan your.server` (add `-p` for another port), after you check it |

2. Commit `uploy.yaml` and the new workflow, then push.
3. Open the **Actions** tab, choose **Deploy staging** and select **Run workflow**.

The workflow downloads a fixed UpLoy release, verifies its checksum, deploys, and rolls back if the health check fails. It runs only when you start it. To deploy on every push, add the `push` trigger shown in the file. To have a person approve each run, add required reviewers to the GitHub environment named after the target, where your plan allows it.

Store webhook addresses for notifications as secrets too. For FTP, FTPS and cPanel targets, and for other `${NAMES}` used in `uploy.yaml`, see [Deploy from CI](docs/ci.md).

## GitLab and dashboard

```sh
uploy ci gitlab staging    # writes a GitLab pipeline
uploy ui                   # opens a view only dashboard on your computer
```

## AI assistants

UpLoy includes an MCP server, so Claude and other assistants can inspect, plan and request deploys. Every deploy or rollback needs your approval in your own terminal. See [AI assistants](docs/ai.md) for setup and limits.

## How a deploy works

<p align="center">
  <img src="docs/how-it-works.svg" alt="Build, compare, approve, upload, go live, health check" width="100%">
</p>

1. Build hooks run on your computer.
2. Local files are compared with the live release.
3. You review the plan and approve it.
4. Only changes are uploaded. Over SSH they go into a new release folder.
5. Over SSH the `current` link switches to the new release in one step.
6. The health check runs. If it fails, you are offered a rollback.

Over SSH, the deploy folder on your server looks like this:

```text
/var/www/shop/
├── current -> releases/20261224-121438-859   # point your web server here
├── releases/                                 # recent versions, kept for rollback
└── shared/                                   # files that survive every deploy
```

## Commands

| Command | What it does |
|---|---|
| `uploy init` | Set up this project |
| `uploy target add`, `list`, `remove` | Manage where you deploy |
| `uploy validate` | Check `uploy.yaml` without connecting |
| `uploy check <target>` | Test the connection and server |
| `uploy plan <target>` | See what a deploy would change |
| `uploy deploy <target>` | Deploy, after you approve the plan |
| `uploy rollback <target>` | Go back to the previous release |
| `uploy releases <target>` | Show what was deployed, and by whom |
| `uploy unlock <target>` | Clear a lock left by an interrupted deploy |
| `uploy env <target>` | List the server's settings, values hidden |
| `uploy env edit` or `push <target>` | Change the settings file from your computer |
| `uploy ssh <target>` | Open a shell in the live release |
| `uploy run <target> -- <command>` | Run one command on the server |
| `uploy ci github` or `gitlab <target>` | Write a deploy pipeline |
| `uploy ui` | Open a view only dashboard |
| `uploy mcp` | Let an AI assistant work with this project |
| `uploy trust` | Let the assistant use this config |
| `uploy approve` | Approve what the assistant asked to do |
| `uploy log` | Show what was done from this computer |

| Useful option | What it does |
|---|---|
| `--dry-run` | Show what would happen and change nothing |
| `--files` | List every changed file in a plan |
| `--rollback-on-failure` | Roll back if the health check fails |
| `--json` | Machine readable output |

## Run your own commands

Hooks run at fixed points of a deploy. Server hooks need SSH. This example puts a Laravel site in maintenance mode while it deploys:

```yaml
hooks:
  before_deploy: ["php artisan down"]
  after_activate: ["php artisan up"]
  deploy_failed: ["php artisan up"]   # so a failure does not leave the site down
```

See [all seven hooks](docs/configuration.md#hooks).

## Several servers and notifications

```yaml
targets:
  production:
    hosts: [web1.example.com, web2.example.com]
    path: /var/www/shop
    approval: required
notify:
  - url: ${SLACK_WEBHOOK_URL}
```

Both servers receive the release before either one switches. See [several servers](docs/configuration.md#several-servers) and [notifications](docs/configuration.md#notifications).

## Security

* Uses your own SSH client and never turns off host key checking.
* Passwords and tokens are never written to `uploy.yaml`.
* `.env` files, private keys, certificates and `auth.json` are not uploaded.
* FTPS and cPanel certificates are verified. Plain FTP is refused unless you allow it.
* Commands in `uploy.yaml` run with your permissions, so read it before using a project you did not write.

See [Security](SECURITY.md) for the limits and how to report a problem.

## Testing and limits

* Tested on Linux against local SSH, SFTP, FTP and FTPS servers. Automated SFTP tests also run on macOS.
* Several servers were tested with two separate SSH servers on one Linux computer, not on two real machines.
* Notifications were tested against a local webhook, not against Slack.
* Drupal, CakePHP, Craft CMS and Express apps were deployed, updated and rolled back on a local SSH server. A Yii 2 app was deployed and migrated, but its web pages could not be checked. Next.js and Nuxt have not been deployed.
* cPanel API support has only been tested against a stand in built from cPanel's documentation.
* A real WordPress site has been deployed to local test servers. New Laravel, Symfony, CodeIgniter and Vue apps have been deployed to local SSH servers, and Laravel over SFTP too.
* The CI pipeline steps were run locally, not yet on GitHub or GitLab.
* Not yet tested on a real shared host or a production site.
* Rollback restores code only. It does not undo database changes. `database_backup` saves a copy you can restore by hand.
* Database backups were tested with Laravel and Symfony on SQLite, MariaDB and PostgreSQL, not with Oracle MySQL. Horizon restarting was not tested against a real Horizon site.
* Ctrl+C stops the deploy, but a command already running on the server may finish.
* Local symbolic links are not uploaded.

## Documentation

* [Getting started](docs/getting-started.md)
* [Configuration, shared hosting and databases](docs/configuration.md)
* [AI assistants](docs/ai.md)
* [Deploy from CI](docs/ci.md)
* [Changes](CHANGELOG.md)
* [Contributing](CONTRIBUTING.md)
* [Security](SECURITY.md)

## Build from source

```sh
go test ./...
go build -o uploy ./cmd/uploy
```

## License

[Apache 2.0](LICENSE)
