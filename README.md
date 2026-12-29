<p align="center">
  <img src="docs/banner.svg" alt="UpLoy: plan, approve and deploy Laravel, Symfony, CodeIgniter, WordPress, PHP and static sites" width="100%">
</p>

<p align="center">
  <a href="https://github.com/farjadtahir/uploy/releases"><img src="https://img.shields.io/github/v/release/farjadtahir/uploy?include_prereleases&label=release" alt="Latest release"></a>
  <a href="https://github.com/farjadtahir/uploy/actions/workflows/ci.yml"><img src="https://github.com/farjadtahir/uploy/actions/workflows/ci.yml/badge.svg" alt="Checks"></a>
  <a href="LICENSE"><img src="https://img.shields.io/github/license/farjadtahir/uploy" alt="Apache 2.0 license"></a>
</p>

<h3 align="center">Deploy your website with confidence: see every change before it goes live.</h3>

<p align="center">
  A free, open source deployment tool for Laravel, WordPress, Symfony, PHP, Node.js and static sites.<br>
  Works with your own server or shared hosting. Nothing to install on the server.
</p>

<p align="center">
  <a href="#install"><b>Install</b></a> ·
  <a href="#upgrade"><b>Upgrade</b></a> ·
  <a href="#quick-start"><b>Quick start</b></a> ·
  <a href="docs/getting-started.md"><b>Guide</b></a> ·
  <a href="#frequently-asked-questions"><b>FAQ</b></a> ·
  <a href="#support-the-project"><b>Support</b></a>
</p>

<p align="center">
  <a href="https://ko-fi.com/B5Y52BKCTP"><img src="https://ko-fi.com/img/githubbutton_sm.svg" alt="ko-fi"></a>
</p>

> **Early release.** UpLoy is young. Try it on a staging server first, and see [what has been tested](#testing-and-limits).

<p align="center">
  <img src="docs/terminal.svg" alt="UpLoy showing the changed files, then deploying to staging" width="90%">
</p>

<p align="center"><sub>Output from a small static site on a local test server.</sub></p>

## Why UpLoy?

Uploading files by hand is slow and easy to get wrong. A missed file or an overwritten setting can take a site down. UpLoy does the same job in a repeatable way:

1. **It shows you the plan.** Every added, changed and removed file, and every server command.
2. **You approve it.** Nothing changes until you say yes.
3. **It deploys safely.** Over SSH the new version goes live in one step.
4. **You can go back.** One command returns to the previous release.

| If you are | UpLoy gives you |
|---|---|
| **A developer** | Framework recipes, hooks, CI pipelines and JSON output |
| **A freelancer or agency** | One tool for client sites, on a VPS or shared hosting |
| **A team** | A history of who deployed what, deploy locks and protected production |
| **A site owner** | A clear preview before anything changes, and a way back |

## Features

| | |
|---|---|
| 🔍 **Plan before apply** | Review files and commands first |
| ⚡ **Safe releases** | The live site switches in one step over SSH |
| ↩️ **Rollback** | Return to an earlier release with one command |
| 🖥️ **Several servers** | Upload to all of them, then switch them together |
| 🔒 **Secrets stay home** | `.env` files, keys and certificates are never uploaded |
| 🛡️ **Protected targets** | Require a typed confirmation for production |
| 🤖 **AI ready** | Assistants can plan and request a deploy, and you approve it |
| 🔁 **CI ready** | A GitHub Action, and pipelines for GitHub and GitLab |
| 🔔 **Notifications** | Send results to Slack or your own webhook |

## Install

Choose your computer. These commands download version 0.12.0.

<details open>
<summary><b>macOS, Apple silicon</b></summary>

```sh
curl -LO https://github.com/farjadtahir/uploy/releases/download/v0.12.0/uploy_0.12.0_darwin_arm64.tar.gz
tar -xzf uploy_0.12.0_darwin_arm64.tar.gz ./uploy
sudo mv uploy /usr/local/bin/
```

</details>

<details>
<summary><b>macOS, Intel</b></summary>

```sh
curl -LO https://github.com/farjadtahir/uploy/releases/download/v0.12.0/uploy_0.12.0_darwin_amd64.tar.gz
tar -xzf uploy_0.12.0_darwin_amd64.tar.gz ./uploy
sudo mv uploy /usr/local/bin/
```

</details>

<details>
<summary><b>Linux</b></summary>

For x86 64 bit. On ARM, replace `amd64` with `arm64`.

```sh
curl -LO https://github.com/farjadtahir/uploy/releases/download/v0.12.0/uploy_0.12.0_linux_amd64.tar.gz
tar -xzf uploy_0.12.0_linux_amd64.tar.gz ./uploy
sudo mv uploy /usr/local/bin/
```

</details>

<details>
<summary><b>Windows</b></summary>

**WSL (recommended, not yet tested).** Open your WSL terminal and follow the Linux steps. Keep your project and SSH key inside WSL.

**Native (experimental).** Download `uploy_0.12.0_windows_amd64.tar.gz` or `uploy_0.12.0_windows_arm64.tar.gz` from [Releases](https://github.com/farjadtahir/uploy/releases), then in PowerShell:

```powershell
tar -xzf uploy_0.12.0_windows_amd64.tar.gz ./uploy.exe
```

Move `uploy.exe` to a folder on your `PATH`. SSH and SFTP also need the OpenSSH client. The Windows program has been built but never run, so try it on a test server first. Keep shell scripts with Unix line endings.

</details>

Then check that it works:

```sh
uploy version
```

To verify a download, compare it with `SHA256SUMS` from the same release. The program is not signed. If you downloaded it with a browser and macOS blocks it, run `xattr -d com.apple.quarantine /usr/local/bin/uploy`.

## Upgrade

Check which version you have, and read [what changed](CHANGELOG.md):

```sh
uploy version
```

**From version 0.13.0**, UpLoy upgrades itself. It asks first, checks the download, and takes `--to <version>` if you want a particular one. If UpLoy is installed in a system folder, use `sudo uploy upgrade`.

```sh
uploy upgrade
```

**From an older version on macOS, Linux and WSL.** This installs the newest release over the copy you use now. It checks the download first and may ask for your password.

```sh
(
  set -e
  cd "$(mktemp -d)"
  latest=$(curl -fsSL -o /dev/null -w '%{url_effective}' https://github.com/farjadtahir/uploy/releases/latest)
  version=${latest##*/v}
  os=$(uname -s | tr '[:upper:]' '[:lower:]')
  arch=$(uname -m)
  case "$arch" in x86_64) arch=amd64 ;; aarch64) arch=arm64 ;; esac
  file=uploy_${version}_${os}_${arch}.tar.gz
  base=https://github.com/farjadtahir/uploy/releases/download/v$version
  curl -fLO "$base/$file"
  curl -fLO "$base/SHA256SUMS"
  if command -v shasum >/dev/null; then
    grep "$file" SHA256SUMS | shasum -a 256 -c -
  else
    grep "$file" SHA256SUMS | sha256sum -c -
  fi
  tar -xzf "$file" ./uploy
  sudo mv uploy "$(command -v uploy || echo /usr/local/bin/uploy)"
)
hash -r
uploy version
```

**From an older version on Windows.** Download the newest file from [Releases](https://github.com/farjadtahir/uploy/releases/latest) and replace your old `uploy.exe` with the one inside.

Your `uploy.yaml` and your releases on the server stay where they are. After you upgrade:

* **Still seeing the old version?** Run `which -a uploy` to find other copies, and remove them.
* **AI assistants.** Restart the assistant so that it starts the new program.
* **CI pipelines.** They stay on the version written in the file. Change it there, for example `farjadtahir/uploy@v0.12.0` in GitHub Actions.

## Quick start

Run these inside your project folder:

```sh
uploy init              # detects the framework and asks a few questions
uploy check staging     # tests the connection and server, changes nothing
uploy plan staging      # shows what would change
uploy deploy staging    # asks first, then deploys
```

That is your first deploy. Later, these help:

```sh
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

Moving from Deployer or a similar tool? See [taking over a site](docs/configuration.md#take-over-a-site-from-another-tool). To deploy only what is committed, set [`source: git`](docs/configuration.md#deploy-the-current-commit).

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

There is a ready [example for every supported framework](examples/README.md).

To check the whole file, including targets you are not using yet, run:

```sh
uploy validate
```

It reports unknown keys, wrong types and mistakes in any target, without connecting anywhere.

### Scripts

```sh
uploy plan staging --json
uploy deploy staging --plan <id> --yes
uploy deploy production --confirm production --rollback-on-failure
```

### Hooks: run your own commands

Hooks run at fixed points of a deploy. Server hooks need SSH. This example puts a Laravel site in maintenance mode while it deploys:

```yaml
hooks:
  before_deploy: ["php artisan down"]
  after_activate: ["php artisan up"]
  deploy_failed: ["php artisan up"]   # so a failure does not leave the site down
```

See [all seven hooks](docs/configuration.md#hooks).

### Tasks and shared files: write it once

Name a command once, run it by hand, or use it in any hook. `import` brings in tasks and hooks that several projects share:

```yaml
import: [deploy/common.yaml]
tasks:
  clear-cache: php artisan cache:clear
hooks:
  after_activate: ["@clear-cache"]
```

```sh
uploy task clear-cache staging
```

See [tasks and shared files](docs/configuration.md#tasks-and-shared-files).

### Several servers and notifications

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

## Deploy with GitHub Actions

Add the UpLoy action to your own workflow:

```yaml
- uses: actions/checkout@v5
- uses: farjadtahir/uploy@v0.12.0
  with:
    target: staging
    ssh-private-key: ${{ secrets.SSH_PRIVATE_KEY }}
    ssh-known-hosts: ${{ secrets.SSH_KNOWN_HOSTS }}
```

Or let UpLoy write the whole workflow for you:

```sh
uploy ci github staging                  # start it by hand from the Actions tab
uploy ci github staging --on-push main   # or also deploy on every push to main
uploy ci gitlab staging                  # GitLab pipeline
```

Protected targets cannot deploy on push. See [Deploy from CI](docs/ci.md) for secrets, inputs and approvals.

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
| `uploy rollback <target>` | Go back to the previous release, or to the one given with `--to` |
| `uploy releases <target>` | Show what was deployed, and by whom |
| `uploy unlock <target>` | Clear a lock left by an interrupted deploy |
| `uploy env <target>` | List the server's settings, values hidden |
| `uploy env edit` or `push <target>` | Change the settings file from your computer |
| `uploy ssh <target>` | Open a shell in the live release |
| `uploy run <target> -- <command>` | Run one command on the server |
| `uploy task <name> <target>` | Run a task you named, or list them with `uploy task` |
| `uploy db backups <target>` | List the database backups on the server |
| `uploy db restore <target>` | Put one of those backups back |
| `uploy upgrade` | Install the newest UpLoy |
| `uploy ci github` or `gitlab <target>` | Write a deploy pipeline |
| `uploy ui` | Open a view only dashboard on your computer |
| `uploy mcp` | Let an AI assistant work with this project |
| `uploy trust` | Let the assistant use this config |
| `uploy approve` | Approve what the assistant asked to do |
| `uploy log` | Show what was done from this computer |

| Useful option | What it does |
|---|---|
| `--dry-run` | Show what would happen and change nothing |
| `--files` | List every changed file in a plan |
| `--adopt` | Take over a site deployed by another tool, such as Deployer |
| `--rollback-on-failure` | Roll back if the health check fails |
| `--json` | Machine readable output |

## Security

* Uses your own SSH client and never turns off host key checking.
* Passwords and tokens are never written to `uploy.yaml`.
* `.env` files, private keys, certificates and `auth.json` are not uploaded.
* FTPS and cPanel certificates are verified. Plain FTP is refused unless you allow it.
* Commands in `uploy.yaml` run with your permissions, so read it before using a project you did not write.

See [Security](SECURITY.md) for the limits and how to report a problem.

## Frequently asked questions

<details>
<summary><b>Is UpLoy free?</b></summary>

Yes. It is open source under the Apache 2.0 license.

</details>

<details>
<summary><b>Do I need to install anything on my server?</b></summary>

No. UpLoy runs on your computer or in your CI pipeline. Your server still needs what your project needs, such as PHP or Node.js.

</details>

<details>
<summary><b>Does it work on shared hosting?</b></summary>

It is made to, over SFTP, FTPS, FTP or the cPanel API. It has not yet been tested on a real shared host. Server commands need SSH.

</details>

<details>
<summary><b>Does it deploy or undo my database?</b></summary>

It does not copy your database. Over SSH, several recipes run your migrations. Rollback restores code only. With `database_backup`, UpLoy saves a copy before migrations and `uploy db restore` puts it back.

</details>

<details>
<summary><b>What happens if a deploy fails?</b></summary>

UpLoy tells you where it stopped and whether the live site changed. Over SSH, the earlier releases stay on the server.

</details>

<details>
<summary><b>Is it safe to commit uploy.yaml?</b></summary>

Yes, as long as you keep passwords and tokens out of it. Use `${NAMES}` or `password_env` to read them from your environment.

</details>

## Testing and limits

<details>
<summary><b>Read what has and has not been tested</b></summary>

* Tested on Linux against local SSH, SFTP, FTP and FTPS servers. Automated SFTP tests also run on macOS.
* Several servers were tested with two separate SSH servers on one Linux computer, not on two real machines.
* Taking over a site from another tool was tested on local SSH servers laid out as Deployer leaves them. One real Laravel site was then taken over from Deployer, on staging and in production, on Ubuntu 24.04 with Apache. On staging it was also rolled back to an UpLoy release and to the last Deployer release.
* `node_modules: true` was tested with a stand in for npm, and on that same site with Node.js 24 and Puppeteer.
* Notifications were tested against a local webhook, not against Slack.
* Drupal, CakePHP, Craft CMS and Express apps were deployed, updated and rolled back on a local SSH server. A Yii 2 app was deployed and migrated, but its web pages could not be checked. Next.js and Nuxt have not been deployed.
* cPanel API support has only been tested against a stand in built from cPanel's documentation.
* A real WordPress site has been deployed to local test servers. New Laravel, Symfony, CodeIgniter and Vue apps have been deployed to local SSH servers, and Laravel over SFTP too.
* The GitHub Action and CI pipeline steps were run locally, not yet on GitHub or GitLab.
* Used in production on one site so far, over SSH. Not yet tested on a real shared host.
* Rollback restores code only. It does not undo database changes. For that, use `database_backup` and `uploy db restore`.
* Database backups were tested with Laravel and Symfony on SQLite, MariaDB and PostgreSQL, not with Oracle MySQL. Horizon restarting was not tested against a real Horizon site.
* Ctrl+C stops the deploy, but a command already running on the server may finish.
* Local symbolic links are not uploaded.

</details>

## Documentation

* [Getting started](docs/getting-started.md)
* [Configuration, shared hosting and databases](docs/configuration.md)
* [AI assistants](docs/ai.md)
* [Deploy from CI](docs/ci.md)
* [Changes](CHANGELOG.md)
* [Contributing](CONTRIBUTING.md)
* [Security](SECURITY.md)

## Contributing

Bug reports, ideas and pull requests are welcome. [Open an issue](https://github.com/farjadtahir/uploy/issues) or read [Contributing](CONTRIBUTING.md). Report security problems [privately](SECURITY.md).

```sh
go test ./...
go build -o uploy ./cmd/uploy
```

## Support the project

If UpLoy saves you time:

* ⭐ **Star this repository.** It helps other developers find it.
* 💬 **Tell us how it went**, especially on a real server or shared host.
* ☕ **Buy me a coffee** to support the work.

[![ko-fi](https://ko-fi.com/img/githubbutton_sm.svg)](https://ko-fi.com/B5Y52BKCTP)

## License

[Apache 2.0](LICENSE)
