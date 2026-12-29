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

The plan also warns before it uploads database dumps (`*.sql`), archives, `*.bak` files, `.npmrc` and `credentials.json`. They are still uploaded unless you add them to `exclude`.

Over SSH, `database/database.sqlite` is kept in `<path>/shared/database`, so deploys and rollbacks use the same data. A new site with `DB_CONNECTION=sqlite` gets an empty database there. The web server user must be able to write to that folder. A site deployed with 0.4.1 or earlier has its database moved there on the next deploy.

For a database with another name, keep it outside the releases, for example in `<path>/shared`, and give its full path in `DB_DATABASE`.

Over SFTP, FTPS and FTP, the database on the server stays where it is. Create it there before the first deploy.

## Symfony

Over SSH, UpLoy runs Composer and, if the `migrations` folder has files, Doctrine migrations. It keeps `.env` and `var/log` in `<path>/shared`.

Local `.env` files are never uploaded, so run `uploy env edit <target>` and give at least `APP_ENV=prod`, `APP_SECRET` and your `DATABASE_URL`. Point the web server at `<path>/current/public`.

A SQLite database inside `var` would be lost on the next deploy. UpLoy stops the deploy and asks you to give a full path under `shared` instead.

## CodeIgniter

This is for CodeIgniter 4. Over SSH, UpLoy runs Composer and, if there are migrations, `spark migrate`. It keeps `.env` and `writable` in `<path>/shared`, so uploads, logs and SQLite databases stay.

Run `uploy env edit <target>`, set `CI_ENVIRONMENT = production`, and point the web server at `<path>/current/public`. The web server user must be able to write to `shared/writable`.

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

Over SSH, UpLoy runs Composer and, after the first deploy, `php craft up`. Add your `CRAFT_` settings with `uploy env edit <target>` before the first deploy, run `php craft install` on the server once, and point the web server at `<path>/current/web`. If you upload assets into a folder under `web`, add it to `shared`, and list `.env`, `storage` and `web/cpresources` there too.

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

There is a ready [example file for every recipe](../examples/README.md).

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

## Deploy the current commit

```yaml
source: git
```

By default UpLoy deploys the project folder as it is, including files that git ignores. With `source: git` it exports the current commit to a temporary folder, and builds and uploads from there. Uncommitted, untracked and ignored files stay on your computer. Files marked `export-ignore` in `.gitattributes` are left out too.

`build` hooks run in that folder, so it has no `node_modules` or `vendor`. Install them there, or link the ones you have. `UPLOY_PROJECT_DIR` is the full path of your project:

```yaml
hooks:
  build: ["npm ci && npm run build"]
  # faster, with the packages you already have:
  # build: ['ln -s "$UPLOY_PROJECT_DIR/node_modules" node_modules && npm run build']
```

Settings that a build reads from an ignored file, such as `VITE_` values in `.env`, are not there either. Set them in the hook.

Use `branch: main` on a target as well, because the commit you have checked out is the one deployed. `require_clean` is always met. Projects with git submodules are refused.

## Node packages for a PHP site

Some PHP sites run Node programs on the server, such as Puppeteer.

```yaml
node_modules: true
```

Over SSH, UpLoy runs `npm ci --omit=dev` on the server before the switch and links the result as `node_modules` in the release. It needs `package.json` and `package-lock.json`, and Node.js on the server. What the site needs at run time must be under `dependencies`.

Packages are installed again only when `package-lock.json`, `.npmrc` or the Node.js version changes. Each version has its own folder in `.uploy/node`, so the live site keeps its packages during a deploy, and a rollback gets the ones it had. Folders that no release uses are removed.

If `npm ci` says that `package.json` and `package-lock.json` are not in sync, the server may have an older npm than the one that wrote the lock file. Use the same npm version in both places. The deploy stops before the switch, so the live site is not affected.

Only those files are copied for the install, so workspaces and local `file:` packages do not work.

## Take over a site from another tool

A site made by Deployer, Capistrano or a similar tool already has `releases`, `shared` and a `current` link. UpLoy stops when it finds one, until you say that it may continue:

```sh
uploy plan staging --adopt      # changes nothing
uploy deploy staging --adopt    # only the first time
```

* The first release is uploaded in full, beside the old ones. Then the `current` link moves.
* `shared` is used as it is. List every shared path the other tool had, except `node_modules` if you use the setting above.
* `uploy rollback` can return to the release that was live before. Later, use `--to` with its name, such as `uploy rollback staging --to 42`. UpLoy never deletes releases of the other tool, so remove them yourself when you no longer need them.
* Permissions that the other tool set inside a release, such as ACLs on `bootstrap/cache`, are not copied. Add a `before_activate` hook if you need them.
* The two tools do not see each other's locks. Stop using the other one for that site.

## Database backup

```yaml
database_backup: true
```

For Laravel and Symfony over SSH. Before migrations run, UpLoy saves a compressed copy of the database to `backups/` inside the deploy folder, readable only by the deploy user. If the backup fails, the deploy stops and the live site stays as it was. The newest copies are kept, as many as `keep_releases`.

The server needs `mysqldump` (or `mariadb-dump`) for MySQL and MariaDB, or `pg_dump` for PostgreSQL. SQLite needs only PHP. Only the default connection is saved.

These copies sit on the same server as the database. They help you undo a bad migration, and they do not replace your regular backups.

### Restoring a backup

```sh
uploy db backups staging                          # what is there
uploy db restore staging                          # choose from a list
uploy db restore staging --to 20261229-101500-000 # or name it
```

A backup carries the name of the release it was taken for, and holds the data **from before that release changed it**.

Restoring replaces the database, so everything written after the backup is lost. UpLoy therefore:

* asks you to type the target's name, on every target. A script needs `--confirm <target>`. AI assistants cannot restore.
* saves the current database first, as `before-restore-…`, and shows the command that undoes the restore. Three of these are kept.
* puts a Laravel site in maintenance mode, and takes it out again afterwards. If a restore stops half way, the site stays down until you have checked it.
* reads the whole backup before touching anything, and refuses one that is damaged or unfinished.

Code does not change. Use `uploy rollback` for that.

What differs between databases:

* **PostgreSQL** restores in one transaction: it all works or nothing changes. Installed extensions are left as they are. Backups made by UpLoy 0.12 and earlier can only be restored by hand, into an empty database.
* **MySQL and MariaDB** cannot undo table changes, so a restore that stops half way leaves a mix. Run it again, or restore the `before-restore-…` copy. Views and triggers become owned by the user in your settings.
* **Tables made after the backup** are kept, and UpLoy names them. In PostgreSQL, their foreign keys to restored tables are removed.

The server needs the `mysql` (or `mariadb`) client, or `psql`. SQLite needs the PHP `sqlite3` extension. With several servers, the database is restored through the first one.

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

## Tasks and shared files

A task is one or more commands with a name.

```yaml
tasks:
  clear-cache: php artisan cache:clear
  refresh:
    - php artisan config:cache
    - php artisan queue:restart
hooks:
  after_activate: ["@clear-cache"]   # a task used in a hook
```

```sh
uploy task                        # list your tasks
uploy task refresh staging        # run one in the live release
uploy task refresh staging --dry-run
```

`uploy task` needs SSH. It stops at the first command that fails, goes to every server of the target, and on a protected target asks you to type its name. A task cannot call another task. In the `build` and `after_deploy_local` hooks, `@name` runs the task on your computer.

To share tasks between projects, keep them in their own file and import it:

```yaml
# uploy.yaml
import: [deploy/common.yaml]
```

```yaml
# deploy/common.yaml
tasks:
  clear-cache: php artisan cache:clear
hooks:
  after_activate: ["@clear-cache"]
exclude: ["*.log"]
```

* An imported file may hold `tasks`, `hooks`, `shared` and `exclude`, and nothing else. Servers, webhooks and approval rules stay in `uploy.yaml`.
* Your `uploy.yaml` wins: its task or hook replaces an imported one of the same name. `exclude` lists are added together.
* The file must be inside the project folder, and it is never uploaded.
* If an imported file changes, run `uploy trust` again before an AI assistant may use the config.

## Several servers

One target can cover several servers that run the same site. It needs SSH.

```yaml
targets:
  production:
    hosts:
      - web1.example.com
      - deploy@web2.example.com
    user: deploy                 # used where an entry names no user
    path: /var/www/shop
    health_check: https://shop.example.com
```

* Every server builds its release before any of them switches. If one fails, none is switched.
* If a switch fails part way, the servers that had already switched go back.
* Database migrations and the database backup run on the first server only, after everything else has worked on the others. Your own hooks run on every server.
* The health check runs once, after all have switched. Point it at your load balancer.
* `uploy rollback` returns all of them to the same release.
* The servers must share the path. Sessions, uploads and caches that visitors need on every server must be somewhere they all reach.

This is not a zero downtime rollout: the servers switch one after another, so for a moment they can serve different releases.

## Notifications

```yaml
notify:
  - url: ${SLACK_WEBHOOK_URL}
  - url: ${OPS_WEBHOOK_URL}
    on: [failure, rollback]      # success, failure, rollback; all when left out
    targets: [production]        # all when left out
```

UpLoy sends a `POST` with JSON. Slack and Mattermost incoming webhooks show the `text` field. The other fields are `event`, `project`, `target`, `release` and `by`. Discord needs its Slack compatible address, ending in `/slack`.

The address is a secret, so keep it in an environment variable. It must use `https`, except on your own computer. Server output is never sent. If a message cannot be sent you get a warning, and the deploy still counts.

## Faster uploads

SFTP, FTPS and FTP send four files at a time. Change it per target with `parallel`, from 1 to 10. If the host allows fewer logins, UpLoy uses the ones it gets. cPanel sends one at a time unless you set `parallel`. Over SSH, changes already travel as one compressed stream.

## Commands on the server

```sh
uploy ssh staging                        # a shell in the live release
uploy run staging -- php artisan about   # one command
uploy run staging "tail -n 50 storage/logs/laravel.log"
```

Put `--` before the command, so that its options are not read as UpLoy's. Quote the whole line to use pipes. With several servers, `run` goes to all of them and `ssh` to the first; pick one with `--host`. A protected target asks you to type its name. These need SSH and are not offered to AI assistants.

## Settings file

```sh
uploy env staging                  # the names of the settings, never their values
uploy env edit staging             # open the file in $EDITOR and save it back
uploy env push staging prod.env    # replace it with a file from this computer
```

The file is `shared/.env`, or the one your recipe uses, such as `wp-config.php`. On hosts that only move files it is the file in the site folder. For other recipes, list `.env` under `shared`.

* Over SSH the last five earlier versions are kept in `.uploy/settings`. Other methods keep none.
* A new file over SSH can be read by the deploy user and its group. If the web server runs as someone else, change its permissions once; later saves keep them.
* For Laravel, the configuration cache is rebuilt after saving, and workers are restarted.
* `edit` keeps a temporary copy on your computer only while it works. If saving fails, it tells you where that copy is.
