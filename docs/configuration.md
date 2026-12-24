# Configuration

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

## Laravel and SQLite

Database files matching `database/*.sqlite*` are never uploaded, removed or restored.

Over SSH, `database/database.sqlite` is kept in `<path>/shared/database`, so deploys and rollbacks use the same data. A new site with `DB_CONNECTION=sqlite` gets an empty database there. The web server user must be able to write to that folder. A site deployed with 0.4.1 or earlier has its database moved there on the next deploy.

For a database with another name, keep it outside the releases, for example in `<path>/shared`, and give its full path in `DB_DATABASE`.

Over SFTP, FTPS and FTP, the database on the server stays where it is. Create it there before the first deploy.

## Symfony

Over SSH, UpLoy runs Composer and, if the `migrations` folder has files, Doctrine migrations. It keeps `.env` and `var/log` in `<path>/shared`.

Local `.env` files are never uploaded, so create `<path>/shared/.env` with at least `APP_ENV=prod`, `APP_SECRET` and your `DATABASE_URL`. Point the web server at `<path>/current/public`.

A SQLite database inside `var` would be lost on the next deploy. UpLoy stops the deploy and asks you to give a full path under `shared` instead.

## CodeIgniter

This is for CodeIgniter 4. Over SSH, UpLoy runs Composer and, if there are migrations, `spark migrate`. It keeps `.env` and `writable` in `<path>/shared`, so uploads, logs and SQLite databases stay.

Create `<path>/shared/.env` with `CI_ENVIRONMENT = production`, and point the web server at `<path>/current/public`. The web server user must be able to write to `shared/writable`.

## Vue, React and other built sites

```yaml
recipe: static
publish: dist          # only this folder is uploaded
hooks:
  build: ["npm ci && npm run build"]
```

`uploy init` sets this up for Vite and Create React App projects. Your source code is not uploaded. `publish` works with the `static` recipe only.

On a host that only moves files, Symfony and CodeIgniter need their dependencies installed on your computer first, and their `.env`, `var` or `writable` folders created on the server.

## Shared hosting (SFTP, FTPS, FTP)

These hosts can move files but not run commands.

```yaml
targets:
  live:
    method: ftps             # sftp, ftps or ftp
    host: ftp.example.com
    user: web@example.com
    path: /public_html
    password_env: SITE_FTP_PASSWORD   # or password_file: ~/.config/uploy/site (chmod 600)
    state_path: /uploy_state          # optional, keep it outside the web root if possible
```

* SFTP uses your SSH key. For FTP and FTPS the password comes from `password_env`, `password_file`, the macOS Keychain (service `uploy:<host>`) or a hidden prompt.
* Plain `ftp` is refused unless you add `allow_plaintext: true`.
* Composer, artisan, migrations and server hooks cannot run. Composer packages are uploaded from your computer, so run `composer install` locally first.
* Files change one by one, so visitors may briefly see a mix of old and new.
* Changed files are uploaded first and moved into place afterwards. A deploy that stops can be run again, and completed uploads are reused.
* Earlier versions are kept in the state folder for rollback. UpLoy removes only files that it uploaded itself.
* The state folder holds a file list and old file versions. Apache is told to block it. On other web servers, set `state_path` outside the web root or block `.uploy` yourself.

With FTP and FTPS, a file name cannot hold a backslash or end in a space, because some servers reject or silently rename these. Rename the file or add it to `exclude`.

## WordPress

`wp-config.php` and `wp-content/uploads` are never uploaded. Over SSH they live in `<path>/shared`; create `shared/wp-config.php` before the first deploy. The project should contain the whole site, not just a theme. The database is not deployed.

## Examples

Ready files are in the `examples` folder.
