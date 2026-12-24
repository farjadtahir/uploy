# Getting started

This guide takes you from nothing to a first deploy and rollback. Use a staging server.

## 1. Install

Download the file for your computer, check it against `SHA256SUMS`, and put it on your path.

```sh
shasum -a 256 -c SHA256SUMS --ignore-missing
tar -xzf uploy_*.tar.gz
sudo mv uploy /usr/local/bin/
```

Or build it yourself with Go:

```sh
go build -o uploy ./cmd/uploy
```

## 2. Check your access

For SSH and SFTP, this must work without asking for a password:

```sh
ssh deploy@staging.example.com
```

Connect once this way so your computer remembers the server key.

SSH deploys need a Linux server. They do not work on a Mac server.

## 3. Set up the project

Run this inside your project folder:

```sh
uploy init
```

UpLoy detects the framework and asks for the server, folder and connection type. The answers are saved in `uploy.yaml`.

## 4. Prepare the server

| Project | Before the first deploy |
|---|---|
| Laravel over SSH | Run `uploy env edit <target>` to create the settings file. If you use SQLite, [read this](configuration.md#laravel-and-sqlite). Point the web server at `<folder>/current/public`. Install PHP and Composer. |
| WordPress over SSH | Create `<folder>/shared/wp-config.php`. Point the web server at `<folder>/current`. |
| Shared hosting | Make sure `.env` or `wp-config.php` is already on the server. |

## 5. Check, plan, deploy

```sh
uploy check staging
uploy plan staging
uploy deploy staging
```

`check` confirms that the server can take a deploy. `plan` lists every change. Neither changes your site. `deploy` shows the plan again and waits for your answer.

## 6. Practise a rollback

Change something small, deploy again, then run:

```sh
uploy rollback staging
```

Rollback restores files. It does not undo database changes.

## Look around in a browser

```sh
uploy ui
```

The dashboard shows your targets, plans, releases and activity. It is view only, runs on your computer alone and stops with Ctrl+C. Do not share the address it prints.

## If something goes wrong

| Message | What to do |
|---|---|
| could not connect | Check the host, user and key, then run `uploy check`. |
| another deploy is running | Wait. If a deploy was interrupted, run `uploy unlock staging`. |
| the last deploy stopped half way | Deploy again to finish, or roll back to restore the live release. |
| no environment file yet | Create the file shown in the message on the server. |
