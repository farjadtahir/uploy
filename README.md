# UpLoy

Deploy web projects over SSH: see the plan, approve it, then apply it.

This covers stages 1 to 3 of the plan: SSH, SFTP, FTPS and FTP deploys for Laravel, WordPress, PHP and static sites, with AI assistant support over MCP.

## Try it on your Mac

A ready binary for Apple silicon is in `dist/`.

```sh
chmod +x dist/uploy
sudo cp dist/uploy /usr/local/bin/uploy
```

If macOS blocks it because it is unsigned, run `xattr -d com.apple.quarantine /usr/local/bin/uploy`.

Then, inside a project you want to deploy:

```sh
uploy init              # detects the framework and asks a few questions
uploy check staging     # tests the connection and the server, changes nothing
uploy plan staging      # shows what would change
uploy deploy staging    # asks first, then deploys
uploy rollback staging  # goes back to the previous release
uploy releases staging  # who deployed what, and when
uploy help
```

Start with a staging or test server.

## What you need

* On your computer: the `ssh` command, with a key that already works for the server. Passwords are not supported.
* On the server: Linux with `sh`, `tar` and the usual file tools. For Laravel also PHP and Composer.
* Your web server should point at `<path>/current` (Laravel: `<path>/current/public`).
* Laravel only: create `<path>/shared/.env` on the server before the first deploy.

## Configuration

`uploy init` writes `uploy.yaml`. It is safe to commit because it holds no secrets.

```yaml
project: shop
recipe: laravel            # laravel, wordpress, php or static
shared: [storage, .env]    # kept between releases
exclude: [tests, "*.log"]  # never uploaded
keep_releases: 5
recipe_steps: true         # false skips composer and artisan
hooks:
  build: ["npm ci && npm run build"]   # on your computer
  before_activate: []                  # on the server, before the switch
  after_activate: []                   # on the server, after the switch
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

## Guides

* [Getting started](docs/getting-started.md)
* [Configuration, shared hosting and WordPress](docs/configuration.md)
* [AI assistants](docs/ai.md)
* [Security](SECURITY.md)

## How a deploy works

1. Build hooks run locally, then local files are hashed and compared with the live release.
2. You see added, changed and removed files and every command that will run on the server.
3. After approval the target is locked. The live release is copied and only changes are uploaded.
4. Shared files are linked and the commands run inside the new folder.
5. The `current` link is switched in one step. A failure before this leaves the live site untouched.
6. The health check runs. If it fails you are offered a rollback.

Files that usually hold secrets (`.env`, keys, certificates, `auth.json`) are never uploaded.

## WordPress

`wp-config.php` and `wp-content/uploads` are never uploaded. Over SSH they live in `<path>/shared`; create `shared/wp-config.php` before the first deploy. The project should contain the whole site, not just a theme. The database is not deployed.

## Scripts and CI

```sh
uploy plan staging --json
uploy deploy staging --plan <id> --yes
uploy deploy production --confirm production --rollback-on-failure
```

## Known limits

* cPanel support is a later stage.
* SSH transfers use a compressed stream of the changed files, so rsync is not needed.
* Rollback restores code only. Database changes and shared files stay as they are.
* Ctrl+C stops the deploy, but a command already running on the server may finish.
* Local symbolic links are not uploaded.
* Tested on Linux against local SSH, SFTP, FTP and FTPS servers, with stand in PHP and Composer. A real WordPress site with a database has also been deployed to local SSH, SFTP and FTPS test servers. WordPress files have been deployed and rolled back over FTP and FTPS on local copies of vsftpd, ProFTPD and Pure-FTPd. The SFTP tests also run on macOS. A new Laravel app with SQLite has been deployed and rolled back over SSH and SFTP on local test servers. Not yet tested on a real shared host or a production Laravel site.

## Build from source

```sh
go test ./...
go build -o uploy ./cmd/uploy
```
