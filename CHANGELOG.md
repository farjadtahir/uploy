# Changes

## 0.13.0 (not released)

* New `tasks`: name a command once, run it with `uploy task <name> <target>`, or use it in a hook as `@name`.
* New `import`: share tasks, hooks, shared paths and exclusions between projects.
* New `uploy db backups` and `uploy db restore`. The current database is saved before a restore.
* New `uploy upgrade` installs the newest release after checking its checksum.
* PostgreSQL backups are now written so that they can be restored over an existing database.

## 0.12.0

* New `source: git` deploys the current commit instead of the project folder, so ignored and uncommitted files are never uploaded.
* New `node_modules: true` installs Node packages on the server for PHP sites that run Node programs.
* New `--adopt` option takes over a site that Deployer or a similar tool deployed, and can roll back to its last release.
* `uploy rollback` now refuses a release written without `--to`, instead of going back to the previous one.

## 0.11.0

* New GitHub Action: `uses: farjadtahir/uploy@v0.11.0` deploys a target from your own workflow.
* `uploy ci github <target> --on-push <branch>` deploys on every push. Protected targets are refused.

## 0.10.1

* The plan warns about database dumps, archives, `.npmrc` and `credentials.json` before they are uploaded. `id_ecdsa` and `id_dsa` keys are now never uploaded.
* Fixed: the GitHub workflow written by `uploy ci` stored webhook addresses in unmasked variables. It now uses secrets.
* Fixed: when a command failed just after the live link had moved, UpLoy said the site was not changed.
* Fixed: after a failed health check, each server now goes back to its own earlier release, and the message names any that could not.
* Fixed: closing the terminal during a deploy left the deploy lock in place.
* Fixed: a port written inside `host` passed `uploy validate`.
* Errors about one of several servers now name it.

## 0.10.0

* A target can list several `hosts`. They receive the release first and switch together.
* `notify` sends a message to Slack or another webhook when a deploy succeeds, fails or is rolled back.
* SFTP, FTPS and FTP upload four files at a time. Set `parallel` to change it.
* New `uploy ssh` and `uploy run` commands.
* New `uploy env` command to list, edit or send the server's settings file.

## 0.9.0

* New recipes: `drupal`, `cakephp`, `yii2`, `craftcms` and `node`.
* Fixed: with the `symfony` or `codeigniter` recipe, `vendor` was not uploaded over SFTP, FTPS, FTP or cPanel, or with `recipe_steps: false`. The deployed site could not run.

## 0.8.0

* New method `cpanel` deploys through the cPanel API with an API token. It is experimental: it has not been run against a real cPanel server yet. Before changing anything it tests the server with throwaway files.
* `uploy validate` checks every target in `uploy.yaml` without connecting.

## 0.7.0

* New hooks: `before_deploy`, `deploy_failed`, `after_rollback` and `after_deploy_local`.
* A target can replace or turn off shared hooks with its own `hooks`.
* Fixed: `uploy trust` did not list a target's `reload` command.

## 0.6.0

* Laravel queue workers and Horizon are restarted after a deploy or rollback.
* `reload` runs a command of your choice on a target after the live release changes.
* `database_backup` saves the database before migrations, for Laravel and Symfony. A failed backup stops the deploy.
* `branch` and `require_clean` restrict what can be deployed to a target.

## 0.5.0

* New recipes for Symfony and CodeIgniter.
* New `publish` setting to upload only a built folder, set up automatically for Vite and Create React App.
* New `uploy ci` command that writes a GitHub Actions or GitLab pipeline.
* New `uploy ui` command: a view only dashboard on your computer.
* Windows builds, with colour, arrow key menus and hidden password typing. Not yet tried on a Windows computer.
* `.github`, `.gitlab` and `.gitlab-ci.yml` are no longer uploaded. A site that has them will see them removed on its next deploy.

## 0.4.2

* Fixed: Laravel deploys uploaded your local `database/database.sqlite` over the one on the server. Database files are now never uploaded.
* Fixed: on Laravel over SSH, the SQLite database lived inside the release, so a rollback brought back old data. It is now kept in `shared/database`.
* FTP and FTPS deploys now stop before changing anything if a file name holds a backslash or ends in a space. Some servers reject or silently rename these.

## 0.4.1

* Fixed: FTPS uploads could be cut short and still be reported as successful. Upload sizes are now checked.
* Fixed: on WordPress over SSH, the shared uploads folder was not created, so media uploads could fail.

## 0.4.0

* Guides, examples, security policy and release build script.
* Tests that deploy over SSH and SFTP to a temporary server on your own computer.
* Known limit: SSH deploys need a Linux server with GNU tools. They do not work on a Mac server.
* Tests for file based deploys, rollback and recovery.
* Fixed: a state folder directly under the FTP root, such as `/uploy_state`, was rejected.

## 0.3.0

* MCP server with approval by a person, audit log and secret removal.

## 0.2.0

* SFTP, FTPS and FTP, resumed uploads and WordPress.

## 0.1.0

* SSH deploys with plan, rollback, locking, hooks and health check.
