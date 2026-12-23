# Changes

## 0.4.0 (not released)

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
