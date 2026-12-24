# Security

## Reporting a problem

Please do not open a public issue for a security problem. Use **Report a vulnerability** on the Security tab of the repository. Include the version, your operating system, the connection type and the steps to reproduce it. Remove passwords, keys and server names.

Reports are handled as soon as possible. No response time is promised yet.

## Supported versions

UpLoy is in early development. Fixes are made in the latest version only.

## What UpLoy does to protect you

* Uses your system SSH client and never turns off host key checking.
* Does not accept a password as a command option or store one in `uploy.yaml`.
* Verifies certificates for FTPS and cPanel, and refuses plain FTP unless you allow it.
* Does not upload `.env`, private keys, certificates or `auth.json`.
* Requires approval from a person for every deploy or rollback asked through MCP.
* Does not offer shell commands or the settings file to AI assistants through MCP.
* `uploy env` lists setting names only, and notifications never include server output or the webhook address.
* Database backups are readable only by the deploy user. They hold all your data, so protect the server and keep the deploy folder outside the web root.
* The dashboard listens on your computer only, needs a new key each time it starts and cannot change a server.

## Limits

* `uploy env edit` writes a copy of the settings to a private temporary folder on your computer while you edit.
* Commands in `uploy.yaml` run with your permissions. Read the file before using a project you did not write.
* A program that can run shell commands as you can get around the MCP approval.
* Secret removal in replies and logs is based on patterns and can miss a secret.
* A cPanel API token can do nearly everything your account can. Give it an expiry date.
* With SFTP, FTP and cPanel, the state folder holds file lists and earlier file versions. Keep it outside the web root.
* The downloads are not signed or notarised yet. Checksums detect a damaged download, but do not prove who made it.
