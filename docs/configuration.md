# Configuration

`uploy init` writes `uploy.yaml`. It is safe to commit because it holds no secrets.

```yaml
project: shop
recipe: laravel            # laravel, symfony, codeigniter, drupal, cakephp,
                           # yii2, craftcms, wordpress, php, node or static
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

## Drupal

For projects made with `drupal/recommended-project`, with the site in `web`. Over SSH, UpLoy runs Composer and, after the first deploy, `drush updatedb` and `drush cache:rebuild`. Add Drush with `composer require drush/drush`, or no updates run.

Create `<path>/shared/web/sites/default/settings.php` before the first deploy, install the site on the server, and point the web server at `<path>/current/web`. Configuration import is not automatic. Add it as a hook if you use it:

```yaml
hooks:
  after_activate: ["vendor/bin/drush config:import --yes"]
```

## CakePHP

Over SSH, UpLoy runs Composer and, if `config/Migrations` has files, `bin/cake migrations migrate`. Create `<path>/shared/config/app_local.php` before the first deploy, with `'debug' => false` so that development plugins are not loaded. Point the web server at `<path>/current/webroot`.

## Yii 2

For the basic project template. Over SSH, UpLoy runs Composer and, if `migrations` has files, `php yii migrate`. Point the web server at `<path>/current/web`.

Set `YII_ENV` to `prod` and `YII_DEBUG` to `false` in both `yii` and `web/index.php`. The template ships in development mode, which loads packages that are not installed on a server, and the migration then fails.

## Craft CMS

Over SSH, UpLoy runs Composer and, after the first deploy, `php craft up`. Create `<path>/shared/.env` with your `CRAFT_` settings before the first deploy, run `php craft install` on the server once, and point the web server at `<path>/current/web`. If you upload assets into a folder under `web`, add it to `shared`, and list `.env`, `storage` and `web/cpresources` there too.

## Node.js

For server apps such as Express, NestJS, Next.js or Nuxt. SSH only. UpLoy installs packages on the server with npm, yarn or pnpm, depending on your lock file, and runs `build` there if `package.json` has one.

A process manager must run the app from `<path>/current`. Tell UpLoy how to restart it:

```yaml
targets:
  production:
    host: example.com
    path: /var/www/app
    reload: pm2 startOrReload /var/www/app/current/ecosystem.config.js
```

Put server variables in `<path>/shared/.env`. Your app has to read that file itself, for example with `dotenv`.

## Vue, React and other built sites

```yaml
recipe: static
publish: dist          # only this folder is uploaded
hooks:
  build: ["npm ci && npm run build"]
```

`uploy init` sets this up for Vite and Create React App projects. Your source code is not uploaded. `publish` works with the `static` recipe only.

On a host that only moves files, Symfony and CodeIgniter need their dependencies installed on your computer first, and their `.env`, `var` or `writable` folders created on the server.

## Shared hosting (SFTP, FTPS, FTP, cPanel)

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

## cPanel API

Experimental: this has been tested against a stand in built from cPanel's documentation, not against a real cPanel server. Try it on a test site first.

```yaml
targets:
  live:
    method: cpanel
    host: example.com               # the address you use for cPanel
    port: 2083                      # optional, this is the default
    user: mycpaneluser
    path: /home/mycpaneluser/public_html
    password_env: CPANEL_TOKEN      # the API token, not your password
```

Create the token in cPanel under Security, then Manage API Tokens. A token can do nearly everything your account can, so keep it secret, give it an expiry date and revoke it when you stop using it. It can also come from `password_file` or a hidden prompt.

Run `uploy check live` first. It creates, reads, renames and deletes throwaway files in the state folder. A deploy does the same before it changes anything, and stops if the server does not behave as expected.

It works like the other methods that only move files: no server commands, and files change one by one. A file name cannot hold a comma. Large sites are slower than over SFTP, so prefer SFTP where your host offers it.

## WordPress

`wp-config.php` and `wp-content/uploads` are never uploaded. Over SSH they live in `<path>/shared`; create `shared/wp-config.php` before the first deploy. The project should contain the whole site, not just a theme. The database is not deployed.

## Examples

Ready files are in the `examples` folder.

## Protecting a target

```yaml
targets:
  production:
    host: example.com
    path: /var/www/app
    branch: main          # deploy only from this branch
    require_clean: true   # refuse uncommitted or untracked files
```

A deploy that breaks a rule changes nothing. `uploy plan` shows what is wrong. Rules do not apply to rollback, so you can always go back. In GitHub Actions and GitLab the branch is read from the variables the service sets.

## Database backup

```yaml
database_backup: true
```

For Laravel and Symfony over SSH. Before migrations run, UpLoy saves a compressed copy of the database to `backups/` inside the deploy folder, readable only by the deploy user. If the backup fails, the deploy stops and the live site stays as it was. The newest copies are kept, as many as `keep_releases`.

The server needs `mysqldump` (or `mariadb-dump`) for MySQL and MariaDB, or `pg_dump` for PostgreSQL. SQLite needs only PHP. Only the default connection is saved.

These copies sit on the same server as the database. They help you undo a bad migration, and they do not replace your regular backups.

**Restoring is manual**, so that nothing overwrites data without you deciding to. Put the site in maintenance mode first. Anything written after the backup is lost, and tables created after it remain.

```sh
# MySQL or MariaDB
gunzip -c backups/RELEASE.sql.gz | mysql -u USER -p DATABASE
# PostgreSQL, into an empty database
gunzip -c backups/RELEASE.sql.gz | psql -U USER -d DATABASE
# SQLite: replace the database file, and delete its -wal and -shm files
gunzip -c backups/RELEASE.sqlite.gz > shared/database/database.sqlite
```

## After the release changes

These run after a deploy and after a rollback. If one fails, you get a warning, because the new release is already live.

**Laravel queue workers** are told to restart with `php artisan queue:restart`, and `horizon:terminate` when Horizon is installed. Your process manager, such as Supervisor, must start them again.

**PHP's cache** can keep serving the old files after the `current` link moves. With nginx, the best fix is to pass the real path to PHP:

```nginx
fastcgi_param SCRIPT_FILENAME $realpath_root$fastcgi_script_name;
fastcgi_param DOCUMENT_ROOT $realpath_root;
```

If you cannot change the web server, give the target a command to run:

```yaml
    reload: sudo -n systemctl reload php8.3-fpm
```

The deploy user must be allowed to run it without a password.

## Hooks

Your own commands, run at fixed points of a deploy.

| Hook | Where | When |
|---|---|---|
| `build` | Your computer | Before files are compared, also during `uploy plan` |
| `before_deploy` | Server, in the live release | Before anything on the server changes. Skipped on the first deploy |
| `before_activate` | Server, in the new release | After the recipe's steps, before the switch |
| `after_activate` | Server, in the live release | After the switch |
| `deploy_failed` | Server, in the live release | When a deploy stops with an error |
| `after_rollback` | Server, in the live release | After a rollback, including an automatic one |
| `after_deploy_local` | Your computer | After a successful deploy and health check |

Maintenance mode during a Laravel deploy:

```yaml
hooks:
  before_deploy: ["php artisan down"]
  after_activate: ["php artisan up"]
  deploy_failed: ["php artisan up"]   # so a failure does not leave the site down
```

If the connection is lost, `deploy_failed` may not be able to run, and UpLoy warns you to check the site.

`after_deploy_local` receives `UPLOY_PROJECT`, `UPLOY_TARGET` and `UPLOY_RELEASE`. Use `$UPLOY_TARGET` on macOS and Linux, or `%UPLOY_TARGET%` on Windows. If it fails you get a warning, because the site is already live.

### Different hooks per target

A hook named on a target replaces the shared one. The others are inherited. An empty list turns a hook off.

```yaml
hooks:
  before_deploy: ["php artisan down"]
  after_activate: ["php artisan up"]
  deploy_failed: ["php artisan up"]
targets:
  staging:
    host: staging.example.com
    path: /var/www/app
    hooks:
      before_deploy: []               # no maintenance mode on staging
      after_activate: ["php artisan db:seed --force"]
```

Server hooks need SSH. For an SFTP or FTP target, turn shared server hooks off with empty lists.
