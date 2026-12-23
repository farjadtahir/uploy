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
